# Architecture

## Overview

`go-redis-rate-limiter` keeps one shared request limit per client key in
Redis, so every replica of a service enforces the same quota. A decision is a
single Lua script execution (`EVALSHA`, with an `EVAL` fallback until the
script is cached): check, consume and bookkeeping are atomic, and the cost is
one round trip per decision.

## Components

| File | Responsibility |
|---|---|
| `goredisratelimiter.go` | `Config`, `Result`, `Limiter`, `Allow`, input validation, fail policy |
| `tokenbucket.go` | Token bucket Lua script and runner |
| `slidingwindow.go` | Sliding window Lua script, runner, member nonces |
| `keys.go` | Pluggable key functions: client IP, HTTP header, gRPC metadata, gRPC peer |
| `http.go` | `net/http` middleware: 429, `Retry-After`, `RateLimit-*` headers |
| `grpc.go` | gRPC unary and stream interceptors: `codes.ResourceExhausted` |
| `errors.go` | `Error` type with machine-readable `Code`, sentinel errors |

## Algorithms

### Token bucket

State is one Redis HASH per key with the fields `tokens` (current fill) and
`ts` (last refill time, Unix milliseconds). Each execution refills
`elapsed_ms * Rate / 1000` tokens capped at `Burst`, consumes the cost when
enough tokens exist, and stores the new fill. The key expires after the time a
full refill needs plus one second, so abandoned keys disappear.

### Sliding window

State is one Redis ZSET per key; each accepted request adds a member scored by
its Unix millisecond timestamp. Each execution first removes members older
than `Window`, then counts the log and adds the request if the count plus the
cost fits `Limit`. Members are unique across processes
(`timestamp : process tag : counter : cost index`). The key expires after
`Window` plus one second.

Both scripts return one reply: `{allowed, remaining, retry_after_ms, reset_ms}`.

## Decisions

- **One round trip per decision.** Both strategies are single scripts; the
  go-redis `redis.Script` helper tries `EVALSHA` and falls back to `EVAL` only
  while the server does not know the script yet.
- **Fail policy, not error handling, in the middleware.** When Redis errors,
  `Allow` applies `Config.FailOpen` to the decision and still returns the
  error so callers can log it. The middleware and interceptors never block a
  request on logging.
- **Injected clock.** `Config.Now` defaults to `time.Now` and can be replaced
  in tests, which keeps refill and window arithmetic deterministic.
- **Key limits.** Keys are rejected when blank or longer than `MaxKeyLength`
  (256 bytes) before Redis is contacted; error messages never contain key
  material.
- **No logging.** The library never logs; callers decide what to do with the
  returned errors.
- **Dependencies.** `github.com/redis/go-redis/v9` provides the Redis client
  and script plumbing, `google.golang.org/grpc` the interceptors;
  `github.com/alicebob/miniredis/v2` is used only by tests as the in-memory
  Redis fake.
