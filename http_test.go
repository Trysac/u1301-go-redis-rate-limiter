package goredisratelimiter_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

func TestHTTPMiddleware(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     2,
		Window:    time.Hour,
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	handler := limiter.HTTPMiddleware(goredisratelimiter.HeaderKey("X-Client-ID"), next)

	request := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/thing", nil)
		req.Header.Set("X-Client-ID", "alice")
		return req
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request())
	if rec.Code != http.StatusOK {
		t.Fatalf("first request: status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("RateLimit-Limit"); got != "2" {
		t.Fatalf("RateLimit-Limit = %q, want %q", got, "2")
	}
	if got := rec.Header().Get("RateLimit-Remaining"); got != "1" {
		t.Fatalf("RateLimit-Remaining = %q, want %q", got, "1")
	}
	resetSeconds, err := strconv.Atoi(rec.Header().Get("RateLimit-Reset"))
	if err != nil || resetSeconds < 3599 || resetSeconds > 3600 {
		t.Fatalf("RateLimit-Reset = %q, want about 3600", rec.Header().Get("RateLimit-Reset"))
	}
	if rec.Body.String() != "ok" {
		t.Fatalf("body = %q, want %q", rec.Body.String(), "ok")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request())
	if rec.Code != http.StatusOK || rec.Header().Get("RateLimit-Remaining") != "0" {
		t.Fatalf("second request: status %d remaining %q", rec.Code, rec.Header().Get("RateLimit-Remaining"))
	}

	// The third request answers 429 with Retry-After and RateLimit-* headers.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request())
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("third request: status = %d, want 429", rec.Code)
	}
	retryAfter, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 {
		t.Fatalf("Retry-After = %q, want a positive number of seconds", rec.Header().Get("Retry-After"))
	}
	if got := rec.Header().Get("RateLimit-Remaining"); got != "0" {
		t.Fatalf("RateLimit-Remaining = %q, want %q", got, "0")
	}
	if got := rec.Header().Get("RateLimit-Limit"); got != "2" {
		t.Fatalf("RateLimit-Limit = %q, want %q", got, "2")
	}
	if !strings.Contains(rec.Body.String(), "too many requests") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestHTTPMiddlewareKeyFuncError(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     5,
		Window:    time.Hour,
	})
	handler := limiter.HTTPMiddleware(goredisratelimiter.HeaderKey("X-Client-ID"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next must not run when the key is unknown")
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestHTTPMiddlewareDefaultKeyFunc(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	handler := limiter.HTTPMiddleware(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	do := func(remote string) int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := do("203.0.113.9:1111"); got != http.StatusOK {
		t.Fatalf("first request from 203.0.113.9: %d, want 200", got)
	}
	if got := do("203.0.113.9:2222"); got != http.StatusTooManyRequests {
		t.Fatalf("second request from the same IP: %d, want 429", got)
	}
	if got := do("198.51.100.3:3333"); got != http.StatusOK {
		t.Fatalf("request from another IP: %d, want 200", got)
	}
}

// TestHTTPMiddlewareRedisFailurePolicy runs the middleware with a dead
// Redis and checks fail-open passes and fail-closed answers 429.
func TestHTTPMiddlewareRedisFailurePolicy(t *testing.T) {
	client := newClosedClient(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	request := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Client-ID", "alice")
		return req
	}

	open, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
		FailOpen:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	open.HTTPMiddleware(goredisratelimiter.HeaderKey("X-Client-ID"), next).ServeHTTP(rec, request())
	if rec.Code != http.StatusOK {
		t.Fatalf("fail-open: status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("RateLimit-Remaining"); got != "" {
		t.Fatalf("fail-open: RateLimit-Remaining = %q, want omitted", got)
	}

	closed, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	closed.HTTPMiddleware(goredisratelimiter.HeaderKey("X-Client-ID"), next).ServeHTTP(rec, request())
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("fail-closed: status = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "1" {
		t.Fatalf("fail-closed: Retry-After = %q, want %q", got, "1")
	}
}
