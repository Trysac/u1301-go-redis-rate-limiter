// Package goredisratelimiter is a small, dependency-free Go library: Distributed rate limiter on Redis with token bucket and sliding window Lua scripts, as net/http and gRPC middleware
//
// The public API is every exported identifier of this root package. Functions are pure: they do
// no I/O, keep no global mutable state and report invalid input through returned errors.
package goredisratelimiter
