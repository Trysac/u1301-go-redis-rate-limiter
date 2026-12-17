# Testing

## Commands

| Task | Command |
|---|---|
| Every gate | `go run ./scripts/check` |
| Tests only | `go test -cover .` |
| Concurrency test | `go test -v -run TestConcurrencyNeverExceedsLimit .` |
| Real-Redis suite | `REDIS_URL=redis://127.0.0.1:6379 go test -v .` |
| p99 latency check | `REDIS_URL=redis://127.0.0.1:6379 go test -v -run TestAddedLatencyP99Under1ms .` |
| Benchmarks | `REDIS_URL=redis://127.0.0.1:6379 go test -bench BenchmarkAllow -benchtime=2000x .` |

## Tiers

The tests are Go test functions in the package's `_test.go` files and run with
`go test .` from the repository root.

- **Unit tests** run against an in-memory Redis fake (`miniredis`, a dev-only
  dependency) and cover the exported surface and its error paths: `New`
  configuration validation, key validation (blank and over-long keys), refill
  and window arithmetic with the injected `Config.Now` clock, the key
  functions, the HTTP middleware and the gRPC interceptors.
- **Concurrency test** (`TestConcurrencyNeverExceedsLimit`). 1000 goroutines,
  each with its own Redis client and `Limiter`, hammer one key; the number of
  allowed requests never exceeds the configured limit, for both algorithms. It
  uses the in-memory fake by default and a real Redis when `REDIS_URL` is set.
- **Failure policy.** Tests with a closed Redis server exercise fail-open and
  fail-closed behaviour end to end through `Allow`, the HTTP middleware and the
  gRPC interceptors, and assert that the error is returned in both modes.
- **Real-Redis checks.** `TestAddedLatencyP99Under1ms` (p99 added latency under
  1 ms), `BenchmarkAllowTokenBucket` and `BenchmarkAllowSlidingWindow` need a
  real local Redis via `REDIS_URL`; they skip with a visible warning when the
  variable is unset or the server is unreachable, so the offline gate still
  passes.

## Determinism

Tests never call a live model or a remote service. Refill and window
arithmetic is tested with an injected clock; HTTP tests use `httptest`
recorders; gRPC interceptors are invoked directly with a fake `ServerStream`.
The only wall-clock-dependent tests are the concurrency test (which asserts a
bound, not exact timing) and the real-Redis latency checks.

## Coverage

The gate (`go run ./scripts/check`: gofmt, vet, tests, coverage) requires at
least 80 % statement coverage of the library; the unit and concurrency tiers
above provide it.
