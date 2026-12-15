package goredisratelimiter_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

// fakeClock is an injectable clock for deterministic limit tests.
type fakeClock struct {
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Add(d time.Duration) { c.now = c.now.Add(d) }

// fakeScripter implements redis.Scripter to test Limiter behaviour without a
// server, and to count round trips.
type fakeScripter struct {
	reply interface{}
}

func (f fakeScripter) Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	return redis.NewCmdResult(f.reply, nil)
}

func (f fakeScripter) EvalSha(ctx context.Context, sha1 string, keys []string, args ...interface{}) *redis.Cmd {
	return redis.NewCmdResult(f.reply, nil)
}

func (f fakeScripter) ScriptExists(ctx context.Context, hashes ...string) *redis.BoolSliceCmd {
	return redis.NewBoolSliceCmd(ctx, []bool{true})
}

func (f fakeScripter) ScriptLoad(ctx context.Context, script string) *redis.StringCmd {
	return redis.NewStringCmd(ctx, "")
}

func (f fakeScripter) EvalRO(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	return redis.NewCmdResult(f.reply, nil)
}

func (f fakeScripter) EvalShaRO(ctx context.Context, sha1 string, keys []string, args ...interface{}) *redis.Cmd {
	return redis.NewCmdResult(f.reply, nil)
}

// countingScripter counts the EVALSHA round trips used by decisions.
type countingScripter struct {
	fakeScripter
	evalShaCalls int
}

func (f *countingScripter) EvalSha(ctx context.Context, sha1 string, keys []string, args ...interface{}) *redis.Cmd {
	f.evalShaCalls++
	return f.fakeScripter.EvalSha(ctx, sha1, keys, args...)
}

// TestAllowUsesSingleRoundTrip proves one decision costs exactly one script
// round trip once the script is cached.
func TestAllowUsesSingleRoundTrip(t *testing.T) {
	scripter := &countingScripter{fakeScripter: fakeScripter{reply: []interface{}{int64(1), int64(9), int64(0), int64(0)}}}
	limiter, err := goredisratelimiter.New(scripter, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     10,
		Window:    time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		res, err := limiter.Allow(context.Background(), "client", 1)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Allowed || res.Remaining != 9 {
			t.Fatalf("decision %d: %+v", i, res)
		}
	}
	if scripter.evalShaCalls != 5 {
		t.Fatalf("5 decisions used %d round trips, want exactly 5", scripter.evalShaCalls)
	}
}

// TestAllowUnexpectedScriptReply covers replies the scripts never produce.
func TestAllowUnexpectedScriptReply(t *testing.T) {
	for _, reply := range []interface{}{
		"not-a-table",
		[]interface{}{int64(1)},
	} {
		limiter, err := goredisratelimiter.New(fakeScripter{reply: reply}, goredisratelimiter.Config{
			Algorithm: goredisratelimiter.SlidingWindow,
			Limit:     5,
			Window:    time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := limiter.Allow(context.Background(), "client", 1)
		if err == nil {
			t.Fatalf("reply %v: want an error", reply)
		}
		if res.Allowed {
			t.Fatalf("reply %v: fail-closed must reject", reply)
		}
		var limErr *goredisratelimiter.Error
		if !errors.As(err, &limErr) || limErr.Code != goredisratelimiter.CodeRedisError {
			t.Fatalf("reply %v: want code %q, got %+v", reply, goredisratelimiter.CodeRedisError, err)
		}
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	client := newTestClient(t)
	if _, err := goredisratelimiter.New(nil, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.TokenBucket, Rate: 1, Burst: 1,
	}); !errors.Is(err, goredisratelimiter.ErrInvalidConfig) {
		t.Fatalf("nil client: want ErrInvalidConfig, got %v", err)
	}
	bad := []struct {
		name string
		cfg  goredisratelimiter.Config
	}{
		{"token bucket rate zero", goredisratelimiter.Config{Algorithm: goredisratelimiter.TokenBucket, Rate: 0, Burst: 1}},
		{"token bucket rate negative", goredisratelimiter.Config{Algorithm: goredisratelimiter.TokenBucket, Rate: -1, Burst: 1}},
		{"token bucket burst zero", goredisratelimiter.Config{Algorithm: goredisratelimiter.TokenBucket, Rate: 1, Burst: 0}},
		{"sliding window limit zero", goredisratelimiter.Config{Algorithm: goredisratelimiter.SlidingWindow, Limit: 0, Window: time.Second}},
		{"sliding window window zero", goredisratelimiter.Config{Algorithm: goredisratelimiter.SlidingWindow, Limit: 1, Window: 0}},
		{"unknown algorithm", goredisratelimiter.Config{Algorithm: goredisratelimiter.Algorithm(42), Limit: 1, Window: time.Second}},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := goredisratelimiter.New(client, tt.cfg)
			if !errors.Is(err, goredisratelimiter.ErrInvalidConfig) {
				t.Fatalf("want ErrInvalidConfig, got %v", err)
			}
			var limErr *goredisratelimiter.Error
			if !errors.As(err, &limErr) || limErr.Code != goredisratelimiter.CodeInvalidConfig {
				t.Fatalf("want machine-readable code %q, got %+v", goredisratelimiter.CodeInvalidConfig, err)
			}
		})
	}
}

func TestNewAcceptsValidConfigs(t *testing.T) {
	client := newTestClient(t)
	for _, cfg := range []goredisratelimiter.Config{
		{Algorithm: goredisratelimiter.TokenBucket, Rate: 1, Burst: 5},
		{Algorithm: goredisratelimiter.SlidingWindow, Limit: 5, Window: time.Minute},
	} {
		if _, err := goredisratelimiter.New(client, cfg); err != nil {
			t.Fatalf("New(%+v) failed: %v", cfg, err)
		}
	}
}

func TestDefaultPrefixApplied(t *testing.T) {
	client := newTestClient(t)
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     3,
		Window:    time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := limiter.Allow(context.Background(), "alice", 1); err != nil {
		t.Fatal(err)
	}
	if exists := client.Exists(context.Background(), "rl:alice").Val(); exists != 1 {
		t.Fatalf("want key rl:alice to exist, got %d", exists)
	}
}

func TestAllowRejectsBadInput(t *testing.T) {
	client := newTestClient(t)
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     3,
		Window:    time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tests := []struct {
		name         string
		key          string
		cost         int
		wantSentinel error
		wantCode     string
	}{
		{"empty key", "", 1, goredisratelimiter.ErrBlankKey, goredisratelimiter.CodeBlankKey},
		{"whitespace key", " \t ", 1, goredisratelimiter.ErrBlankKey, goredisratelimiter.CodeBlankKey},
		{"key too long", strings.Repeat("a", goredisratelimiter.MaxKeyLength+1), 1, goredisratelimiter.ErrKeyTooLong, goredisratelimiter.CodeKeyTooLong},
		{"cost zero", "alice", 0, goredisratelimiter.ErrInvalidCost, goredisratelimiter.CodeInvalidCost},
		{"cost negative", "alice", -1, goredisratelimiter.ErrInvalidCost, goredisratelimiter.CodeInvalidCost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := limiter.Allow(ctx, tt.key, tt.cost)
			if !errors.Is(err, tt.wantSentinel) {
				t.Fatalf("want %v, got %v", tt.wantSentinel, err)
			}
			var limErr *goredisratelimiter.Error
			if !errors.As(err, &limErr) || limErr.Code != tt.wantCode {
				t.Fatalf("want code %q, got %+v", tt.wantCode, err)
			}
			if res.Allowed {
				t.Fatal("rejected input must not be allowed")
			}
		})
	}
	// A key of exactly MaxKeyLength bytes is accepted.
	if _, err := limiter.Allow(ctx, strings.Repeat("b", goredisratelimiter.MaxKeyLength), 1); err != nil {
		t.Fatalf("key of MaxKeyLength bytes should be accepted, got %v", err)
	}
}

func TestTokenBucketDecisions(t *testing.T) {
	client := newTestClient(t)
	clock := newFakeClock()
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.TokenBucket,
		Rate:      2, // tokens per second
		Burst:     3,
		Now:       clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	steps := []struct {
		name        string
		advance     time.Duration
		cost        int
		wantAllowed bool
		wantRemain  int
		wantRetry   time.Duration
		wantReset   time.Duration
	}{
		{"first request", 0, 1, true, 2, 0, 500 * time.Millisecond},
		{"second request", 0, 1, true, 1, 0, 1000 * time.Millisecond},
		{"third request", 0, 1, true, 0, 0, 1500 * time.Millisecond},
		{"fourth request denied", 0, 1, false, 0, 500 * time.Millisecond, 1500 * time.Millisecond},
		{"refilled one token", 600 * time.Millisecond, 1, true, 0, 0, 1400 * time.Millisecond},
		{"refilled full bucket", 1400 * time.Millisecond, 3, true, 0, 0, 1500 * time.Millisecond},
	}
	for _, tt := range steps {
		clock.Add(tt.advance)
		res, err := limiter.Allow(ctx, "bucket-client", tt.cost)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if res.Allowed != tt.wantAllowed {
			t.Fatalf("%s: Allowed = %v, want %v", tt.name, res.Allowed, tt.wantAllowed)
		}
		if res.Remaining != tt.wantRemain {
			t.Fatalf("%s: Remaining = %d, want %d", tt.name, res.Remaining, tt.wantRemain)
		}
		if res.RetryAfter != tt.wantRetry {
			t.Fatalf("%s: RetryAfter = %v, want %v", tt.name, res.RetryAfter, tt.wantRetry)
		}
		if res.Reset != tt.wantReset {
			t.Fatalf("%s: Reset = %v, want %v", tt.name, res.Reset, tt.wantReset)
		}
	}
}

func TestTokenBucketCostAboveBurst(t *testing.T) {
	client := newTestClient(t)
	clock := newFakeClock()
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.TokenBucket,
		Rate:      2,
		Burst:     3,
		Now:       clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := limiter.Allow(context.Background(), "big-cost", 4)
	if err != nil {
		t.Fatal(err)
	}
	if res.Allowed {
		t.Fatal("cost above burst must be denied")
	}
	if res.RetryAfter != 500*time.Millisecond {
		t.Fatalf("RetryAfter = %v, want 500ms", res.RetryAfter)
	}
}

func TestSlidingWindowDecisions(t *testing.T) {
	client := newTestClient(t)
	clock := newFakeClock()
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     2,
		Window:    time.Second,
		Now:       clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	steps := []struct {
		name        string
		advance     time.Duration
		cost        int
		wantAllowed bool
		wantRemain  int
		wantRetry   time.Duration
		wantReset   time.Duration
	}{
		{"first request", 0, 1, true, 1, 0, 1000 * time.Millisecond},
		{"second request", 0, 1, true, 0, 0, 1000 * time.Millisecond},
		{"third request denied", 0, 1, false, 0, 1000 * time.Millisecond, 1000 * time.Millisecond},
		{"window slid", 1100 * time.Millisecond, 1, true, 1, 0, 1000 * time.Millisecond},
	}
	for _, tt := range steps {
		clock.Add(tt.advance)
		res, err := limiter.Allow(ctx, "window-client", tt.cost)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if res.Allowed != tt.wantAllowed {
			t.Fatalf("%s: Allowed = %v, want %v", tt.name, res.Allowed, tt.wantAllowed)
		}
		if res.Remaining != tt.wantRemain {
			t.Fatalf("%s: Remaining = %d, want %d", tt.name, res.Remaining, tt.wantRemain)
		}
		if res.RetryAfter != tt.wantRetry {
			t.Fatalf("%s: RetryAfter = %v, want %v", tt.name, res.RetryAfter, tt.wantRetry)
		}
		if res.Reset != tt.wantReset {
			t.Fatalf("%s: Reset = %v, want %v", tt.name, res.Reset, tt.wantReset)
		}
	}
}

func TestSlidingWindowCost(t *testing.T) {
	client := newTestClient(t)
	clock := newFakeClock()
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     5,
		Window:    time.Minute,
		Now:       clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	res, err := limiter.Allow(ctx, "costly", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Allowed || res.Remaining != 2 {
		t.Fatalf("cost 3: Allowed %v Remaining %d, want true 2", res.Allowed, res.Remaining)
	}
	res, err = limiter.Allow(ctx, "costly", 3)
	if err != nil {
		t.Fatal(err)
	}
	if res.Allowed || res.RetryAfter < 1 {
		t.Fatalf("cost 3 again: Allowed %v RetryAfter %v, want denied with a retry hint", res.Allowed, res.RetryAfter)
	}
	// A cost above the whole limit can never fit and waits out the window.
	res, err = limiter.Allow(ctx, "never-fits", 6)
	if err != nil {
		t.Fatal(err)
	}
	if res.Allowed || res.RetryAfter != time.Minute {
		t.Fatalf("cost above limit: Allowed %v RetryAfter %v, want denied with the full window", res.Allowed, res.RetryAfter)
	}
}

func TestKeysAreIndependent(t *testing.T) {
	client := newTestClient(t)
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := limiter.Allow(ctx, "alice", 1)
	if err != nil || !first.Allowed {
		t.Fatalf("alice first: %+v %v", first, err)
	}
	second, err := limiter.Allow(ctx, "alice", 1)
	if err != nil || second.Allowed {
		t.Fatalf("alice second: %+v %v", second, err)
	}
	other, err := limiter.Allow(ctx, "bob", 1)
	if err != nil || !other.Allowed {
		t.Fatalf("bob: %+v %v", other, err)
	}
}

// TestRedisFailurePolicy exercises fail-open and fail-closed both ways.
func TestRedisFailurePolicy(t *testing.T) {
	client := newClosedClient(t)
	ctx := context.Background()
	base := goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     5,
		Window:    time.Minute,
	}

	openCfg := base
	openCfg.FailOpen = true
	open, err := goredisratelimiter.New(client, openCfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := open.Allow(ctx, "k", 1)
	if err == nil {
		t.Fatal("fail-open must still report the redis error")
	}
	if !res.Allowed {
		t.Fatal("fail-open must allow the request")
	}
	if !errors.Is(err, goredisratelimiter.ErrRedisError) {
		t.Fatalf("want ErrRedisError, got %v", err)
	}
	if res.Remaining != -1 || res.Reset != -1 {
		t.Fatalf("unknown quota must be -1, got remaining %d reset %d", res.Remaining, res.Reset)
	}

	closed, err := goredisratelimiter.New(client, base)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := closed.Allow(ctx, "k", 1)
	if err == nil {
		t.Fatal("fail-closed must still report the redis error")
	}
	if res2.Allowed {
		t.Fatal("fail-closed must reject the request")
	}
}

func TestErrorBehaviour(t *testing.T) {
	plain := &goredisratelimiter.Error{Code: "some_code", Message: "plain message"}
	if got := plain.Error(); got != "plain message" {
		t.Fatalf("Error() = %q", got)
	}
	cause := errors.New("boom")
	wrapped := &goredisratelimiter.Error{Code: "some_code", Message: "wrapped", Err: cause}
	if got := wrapped.Error(); got != "wrapped: boom" {
		t.Fatalf("Error() = %q", got)
	}
	if !errors.Is(wrapped, cause) {
		t.Fatal("Unwrap must expose the cause")
	}
	sibling := &goredisratelimiter.Error{Code: goredisratelimiter.CodeBlankKey, Message: "other instance"}
	if !errors.Is(sibling, goredisratelimiter.ErrBlankKey) {
		t.Fatal("errors.Is must match by code")
	}
	if errors.Is(sibling, goredisratelimiter.ErrInvalidConfig) {
		t.Fatal("different codes must not match")
	}
	if errors.Is(errors.New("other"), goredisratelimiter.ErrBlankKey) {
		t.Fatal("foreign errors must not match")
	}
}

func TestAlgorithmString(t *testing.T) {
	tests := []struct {
		alg  goredisratelimiter.Algorithm
		want string
	}{
		{goredisratelimiter.TokenBucket, "token_bucket"},
		{goredisratelimiter.SlidingWindow, "sliding_window"},
		{goredisratelimiter.Algorithm(42), "unknown"},
	}
	for _, tt := range tests {
		if got := tt.alg.String(); got != tt.want {
			t.Fatalf("Algorithm(%d).String() = %q, want %q", int(tt.alg), got, tt.want)
		}
	}
}

// TestConcurrencyNeverExceedsLimit runs 1000 goroutines as distinct clients
// (one Redis client and limiter each) against one key and asserts the
// configured limit is never exceeded, for both algorithms. It uses the
// in-memory Redis fake by default and a real Redis when REDIS_URL is set.
func TestConcurrencyNeverExceedsLimit(t *testing.T) {
	const (
		goroutines = 1000 // distinct clients hammering one key
		limit      = 100  // the configured limit
	)
	cases := []struct {
		name string
		cfg  goredisratelimiter.Config
	}{
		{"token_bucket", goredisratelimiter.Config{Algorithm: goredisratelimiter.TokenBucket, Rate: 0.001, Burst: limit}},
		{"sliding_window", goredisratelimiter.Config{Algorithm: goredisratelimiter.SlidingWindow, Limit: limit, Window: time.Hour}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			addr := testRedisAddr(t)
			limiters := make([]*goredisratelimiter.Limiter, 0, goroutines)
			for i := 0; i < goroutines; i++ {
				client := redis.NewClient(&redis.Options{Addr: addr})
				t.Cleanup(func() { _ = client.Close() })
				limiter, err := goredisratelimiter.New(client, tt.cfg)
				if err != nil {
					t.Fatal(err)
				}
				limiters = append(limiters, limiter)
			}
			var allowed atomic.Int64
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := 0; i < goroutines; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					limiter := limiters[i]
					<-start
					res, err := limiter.Allow(context.Background(), "shared-client-key", 1)
					if err != nil {
						t.Errorf("Allow: %v", err)
						return
					}
					if res.Allowed {
						allowed.Add(1)
					}
				}(i)
			}
			close(start)
			wg.Wait()
			if got := allowed.Load(); got > limit {
				t.Fatalf("%d goroutines exceeded the configured limit: %d allowed, limit %d", goroutines, got, limit)
			}
			if got := allowed.Load(); got != limit {
				t.Fatalf("want exactly %d allowed, got %d", limit, got)
			}
		})
	}
}
