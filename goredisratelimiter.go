package goredisratelimiter

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Algorithm selects the limiting strategy that runs inside Redis.
type Algorithm uint8

const (
	// TokenBucket keeps a bucket of Burst tokens, refilled steadily at Rate
	// tokens per second. Each request consumes its cost in tokens; an empty
	// bucket rejects the request until enough tokens have refilled.
	TokenBucket Algorithm = iota
	// SlidingWindow keeps a timestamped log of requests covering the last
	// Window and rejects a request once it holds Limit entries.
	SlidingWindow
)

// String returns a stable, machine-readable name for the algorithm.
func (a Algorithm) String() string {
	switch a {
	case TokenBucket:
		return "token_bucket"
	case SlidingWindow:
		return "sliding_window"
	default:
		return "unknown"
	}
}

const (
	// DefaultPrefix prefixes every Redis key when Config.Prefix is empty.
	DefaultPrefix = "rl:"
	// MaxKeyLength is the maximum accepted length, in bytes, of a rate limit
	// key. Longer keys are rejected before Redis is contacted.
	MaxKeyLength = 256
)

// Result is the outcome of one rate limit decision.
type Result struct {
	// Allowed reports whether the request may proceed.
	Allowed bool
	// Remaining is the quota left after this decision, or -1 when unknown
	// (only when Redis failed).
	Remaining int
	// RetryAfter is how long the caller should wait before retrying; zero
	// when the request was allowed.
	RetryAfter time.Duration
	// Reset is how long until the quota is full again (token bucket) or the
	// window is empty again (sliding window); -1 when unknown.
	Reset time.Duration
}

// Config configures a Limiter. New rejects zero values for the fields the
// selected algorithm needs; Prefix defaults to DefaultPrefix and Now
// defaults to time.Now.
type Config struct {
	// Algorithm selects the strategy.
	Algorithm Algorithm
	// Rate is the sustained refill rate in tokens per second (TokenBucket).
	Rate float64
	// Burst is the bucket capacity (TokenBucket).
	Burst int
	// Limit is the number of requests allowed per Window (SlidingWindow).
	Limit int
	// Window is the sliding window length (SlidingWindow).
	Window time.Duration
	// Prefix is prepended to every Redis key.
	Prefix string
	// FailOpen selects the policy when Redis errors: true lets the request
	// pass, false rejects it. The error is returned either way.
	FailOpen bool
	// Now overrides the clock, mainly for tests. Defaults to time.Now.
	Now func() time.Time
}

// Limiter enforces one shared rate limit per key atomically in Redis. Every
// decision is a single Lua script execution: one round trip once the script
// is cached.
type Limiter struct {
	client redis.Scripter
	cfg    Config
	script *redis.Script
	limit  int
	now    func() time.Time
}

// New validates cfg and returns a Limiter. All processes using the same
// Redis and the same Config share one limit per key.
func New(client redis.Scripter, cfg Config) (*Limiter, error) {
	if client == nil {
		return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: redis client must not be nil"}
	}
	var script *redis.Script
	var limit int
	switch cfg.Algorithm {
	case TokenBucket:
		if cfg.Rate <= 0 {
			return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: token bucket requires Rate > 0"}
		}
		if cfg.Burst < 1 {
			return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: token bucket requires Burst >= 1"}
		}
		script = redis.NewScript(tokenBucketScript)
		limit = cfg.Burst
	case SlidingWindow:
		if cfg.Limit < 1 {
			return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: sliding window requires Limit >= 1"}
		}
		if cfg.Window <= 0 {
			return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: sliding window requires Window > 0"}
		}
		script = redis.NewScript(slidingWindowScript)
		limit = cfg.Limit
	default:
		return nil, &Error{Code: CodeInvalidConfig, Message: "goredisratelimiter: unknown algorithm " + strconv.Itoa(int(cfg.Algorithm))}
	}
	if cfg.Prefix == "" {
		cfg.Prefix = DefaultPrefix
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Limiter{client: client, cfg: cfg, script: script, limit: limit, now: now}, nil
}

// Allow decides atomically whether cost units of quota may be consumed by
// key. All replicas using the same Redis share the decision.
//
// When Redis fails, Allow applies the configured fail-open or fail-closed
// policy to Result.Allowed and also returns an *Error with CodeRedisError so
// callers can observe the failure; Remaining and Reset are -1 in that case.
func (l *Limiter) Allow(ctx context.Context, key string, cost int) (Result, error) {
	if cost < 1 {
		return Result{}, &Error{Code: CodeInvalidCost, Message: ErrInvalidCost.Message}
	}
	if strings.TrimSpace(key) == "" {
		return Result{}, &Error{Code: CodeBlankKey, Message: ErrBlankKey.Message}
	}
	if len(key) > MaxKeyLength {
		return Result{}, &Error{Code: CodeKeyTooLong, Message: "goredisratelimiter: key exceeds " + strconv.Itoa(MaxKeyLength) + " bytes"}
	}
	res, err := l.decide(ctx, l.cfg.Prefix+key, cost)
	if err != nil {
		return Result{Allowed: l.cfg.FailOpen, Remaining: -1, Reset: -1},
			&Error{Code: CodeRedisError, Message: ErrRedisError.Message, Err: err}
	}
	return res, nil
}

// decide runs the Lua script for the configured algorithm.
func (l *Limiter) decide(ctx context.Context, key string, cost int) (Result, error) {
	now := l.now()
	if l.cfg.Algorithm == TokenBucket {
		return l.runTokenBucket(ctx, key, cost, now)
	}
	return l.runSlidingWindow(ctx, key, cost, now)
}

// parseScriptReply converts the four-value Lua reply {allowed, remaining,
// retry_after_ms, reset_ms} into a Result.
func parseScriptReply(out interface{}) (Result, error) {
	values, ok := out.([]interface{})
	if !ok || len(values) != 4 {
		return Result{}, &Error{Code: CodeRedisError, Message: "goredisratelimiter: unexpected Lua script reply"}
	}
	allowed, _ := values[0].(int64)
	remaining, _ := values[1].(int64)
	retryAfterMs, _ := values[2].(int64)
	resetMs, _ := values[3].(int64)
	return Result{
		Allowed:    allowed == 1,
		Remaining:  int(remaining),
		RetryAfter: time.Duration(retryAfterMs) * time.Millisecond,
		Reset:      time.Duration(resetMs) * time.Millisecond,
	}, nil
}
