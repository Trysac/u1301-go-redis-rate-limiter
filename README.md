# go-redis-rate-limiter

[![CI](https://github.com/Trysac/u1301-go-redis-rate-limiter/actions/workflows/ci.yml/badge.svg)](https://github.com/Trysac/u1301-go-redis-rate-limiter/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Trysac/u1301-go-redis-rate-limiter.svg)](https://pkg.go.dev/github.com/Trysac/u1301-go-redis-rate-limiter)
[![Go Report Card](https://goreportcard.com/badge/github.com/Trysac/u1301-go-redis-rate-limiter)](https://goreportcard.com/report/github.com/Trysac/u1301-go-redis-rate-limiter)
[![License: MIT](https://img.shields.io/badge/License-MIT-informational.svg)](LICENSE)

A distributed rate limiter for Go services running several replicas. The limit
lives in Redis and every replica enforces the same quota per client key. The
token bucket and the sliding window strategies both run as one Lua script, so
check, consume and bookkeeping happen atomically and a decision costs a single
round trip once the script is cached.

## Why

An in-process limiter gives each replica its own budget, so N replicas allow N
times the configured limit. A naive Redis `INCR`-and-compare counter races
under load: two callers can read the same count and both be admitted. This
library keeps the whole decision inside one Lua script executed by Redis, so
the read, the check and the write cannot interleave. The concurrency test
`TestConcurrencyNeverExceedsLimit` runs 1000 goroutines, each with its own
Redis client and `Limiter`, against one key and asserts that the number of
allowed requests never exceeds the configured limit for either algorithm.

## Install

```sh
go get github.com/Trysac/u1301-go-redis-rate-limiter
```

The package name is `goredisratelimiter`. Requires Go >= 1.23 and Redis >=
2.6.0 (Lua scripting).

## Usage

```go
client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
	Algorithm: goredisratelimiter.SlidingWindow,
	Limit:     100,
	Window:    time.Minute,
})
if err != nil {
	log.Fatal(err)
}
res, err := limiter.Allow(context.Background(), "client-1", 1)
```

`res.Allowed`, `res.Remaining`, `res.RetryAfter` and `res.Reset` describe the
decision; `err` is non-nil when Redis failed or the input was rejected.

### net/http middleware

```go
handler := limiter.HTTPMiddleware(
	goredisratelimiter.HeaderKey("X-Client-ID"),
	myHandler,
)
```

Allowed requests reach `myHandler` with `RateLimit-Limit`,
`RateLimit-Remaining` and `RateLimit-Reset` headers. Rejected requests answer
**429** with a `Retry-After` header plus the same `RateLimit-*` headers.

### gRPC interceptors

```go
srv := grpc.NewServer(
	grpc.ChainUnaryInterceptor(limiter.UnaryServerInterceptor(goredisratelimiter.MetadataKey("client-id"))),
	grpc.ChainStreamInterceptor(limiter.StreamServerInterceptor(goredisratelimiter.MetadataKey("client-id"))),
)
```

Rejected RPCs and streams fail with `codes.ResourceExhausted` and a message
that says when to retry.

### Key functions

The client key is pluggable: `ClientIPKey` (HTTP `RemoteAddr`), `HeaderKey`
(any HTTP header), `PeerIPKey` (gRPC peer address) and `MetadataKey` (gRPC
metadata). `HeaderKey` and `MetadataKey` read a single value and trim
whitespace; the caller decides which header or metadata key is trustworthy.

### Fail-open / fail-closed

When Redis errors, `Config.FailOpen` decides: `true` lets the request pass,
`false` rejects it. The error is returned either way so callers can log it;
the library itself never logs.

## API

`goredisratelimiter.New(client, cfg)` returns a `*Limiter` and validates the
configuration before any Redis call.

| `Config` field | Meaning |
|---|---|
| `Algorithm` | `goredisratelimiter.TokenBucket` or `goredisratelimiter.SlidingWindow` |
| `Limit`, `Window` | sliding window: maximum requests per window |
| `Rate`, `Burst` | token bucket: refill rate in tokens per second and bucket capacity |
| `FailOpen` | decision applied when Redis returns an error |
| `Prefix` | prefix for every Redis key the limiter writes |
| `Now` | clock used for refill and window arithmetic; defaults to `time.Now` |

`(*Limiter).Allow(ctx, key, cost)` executes one script and returns a `*Result`
with `Allowed`, `Remaining`, `RetryAfter` and `Reset`, plus an error.

`errors.go` defines an `Error` type carrying a machine-readable `Code`, with
sentinel errors for configuration and key validation failures. Redis failures
are returned with `Config.FailOpen` already applied to the decision.

Limits: keys are rejected when blank or longer than `MaxKeyLength` (256 bytes)
before Redis is contacted, and key material never appears in an error message.
Every script sets a TTL on the keys it touches, so abandoned keys expire.
Adapters: `HTTPMiddleware`, `UnaryServerInterceptor` and
`StreamServerInterceptor`.

## How to verify

```sh
# Full gate: gofmt, vet, tests (in-memory Redis fake), coverage >= 80 %
go run ./scripts/check

# Concurrency test against a real Redis (the in-memory fake is used by default)
REDIS_URL=redis://127.0.0.1:6379 go test -v -run TestConcurrencyNeverExceedsLimit .

# p99 added latency with local Redis: must stay under 1 ms (skips without Redis)
REDIS_URL=redis://127.0.0.1:6379 go test -v -run TestAddedLatencyP99Under1ms .

# Benchmarks (skipped with a warning without Redis)
REDIS_URL=redis://127.0.0.1:6379 go test -bench BenchmarkAllow -benchtime=2000x .
```

## Benchmarks

`BenchmarkAllowTokenBucket` and `BenchmarkAllowSlidingWindow` measure the
added latency of one decision against a local Redis and report the p99 in
microseconds (`p99-µs`). With a local Redis the p99 added latency is under
1 ms; without `REDIS_URL` the benchmarks skip with a warning.

## Security

See [docs/SECURITY.md](docs/SECURITY.md) for the threat model: untrusted keys
are length-capped and never logged, the Lua scripts are fixed constants that
never interpolate user input, and the fail-open/fail-closed policy is an
explicit decision per endpoint.

## License

MIT — see [LICENSE](LICENSE).
