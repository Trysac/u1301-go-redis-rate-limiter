package goredisratelimiter

import (
	"net/http"
	"strconv"
	"time"
)

// HTTPMiddleware returns a handler that rate limits next with this limiter
// before dispatching to it. keyFunc picks the client key; nil selects
// ClientIPKey.
//
// Allowed requests reach next with RateLimit-Limit, RateLimit-Remaining and
// RateLimit-Reset headers. Rejected requests answer HTTP 429 with a
// Retry-After header plus the same RateLimit-* headers. A failing keyFunc
// answers HTTP 500; Redis failures follow the configured fail-open or
// fail-closed policy.
func (l *Limiter) HTTPMiddleware(keyFunc HTTPKeyFunc, next http.Handler) http.Handler {
	if keyFunc == nil {
		keyFunc = ClientIPKey
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, err := keyFunc(r)
		if err != nil {
			http.Error(w, "rate limiter: could not determine client key", http.StatusInternalServerError)
			return
		}
		// Redis failures follow the configured fail-open or fail-closed policy.
		res, _ := l.Allow(r.Context(), key, 1)
		w.Header().Set("RateLimit-Limit", strconv.Itoa(l.limit))
		if res.Remaining >= 0 {
			w.Header().Set("RateLimit-Remaining", strconv.Itoa(res.Remaining))
		}
		if res.Reset >= 0 {
			w.Header().Set("RateLimit-Reset", strconv.FormatInt(ceilSeconds(res.Reset), 10))
		}
		if !res.Allowed {
			retry := ceilSeconds(res.RetryAfter)
			if retry < 1 {
				retry = 1
			}
			w.Header().Set("Retry-After", strconv.FormatInt(retry, 10))
			http.Error(w, "rate limiter: too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ceilSeconds rounds a duration up to whole seconds, minimum 0.
func ceilSeconds(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return int64((d + time.Second - 1) / time.Second)
}
