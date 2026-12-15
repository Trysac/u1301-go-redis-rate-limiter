package goredisratelimiter

// Package goredisratelimiter provides a distributed rate limiter backed by
// Redis.
//
// Every replica of a service points at the same Redis and shares one limit
// per client key. Both strategies, a token bucket and a sliding window, run
// as single Lua scripts, so a decision costs exactly one round trip after
// the script is cached, and the check-and-consume step is atomic even under
// heavy concurrency.
//
// The limiter plugs into net/http through [Limiter.HTTPMiddleware], which
// answers rejected requests with HTTP 429 plus Retry-After and RateLimit-*
// headers, and into gRPC through [Limiter.UnaryServerInterceptor] and
// [Limiter.StreamServerInterceptor], which reject with
// codes.ResourceExhausted. The key that identifies a client is pluggable:
// client IP, an HTTP header or gRPC metadata. When Redis fails, a
// configurable fail-open or fail-closed policy decides whether requests
// pass.
