# Project record

## Objective

Distributed rate limiter on Redis with token bucket and sliding window Lua
scripts, exposed as a Go library (`github.com/Trysac/u1301-go-redis-rate-limiter`,
package `goredisratelimiter`) with net/http and gRPC middleware.

## Scope

In scope, as implemented and tested in this repository:

- Sliding window and token bucket strategies, each executed as one Lua script
  (one round trip per decision) returning allowed, remaining, retry-after and
  reset.
- Pluggable client key functions: `ClientIPKey`, `HeaderKey`, `PeerIPKey`,
  `MetadataKey`.
- `net/http` middleware answering 429 with `Retry-After` and `RateLimit-*`
  headers; gRPC unary and stream interceptors answering
  `codes.ResourceExhausted`.
- Configurable fail-open / fail-closed policy for Redis errors, with the error
  always returned to the caller.
- Key validation (blank or longer than 256 bytes is rejected) and TTLs on every
  key the limiter writes.
- Tests against an in-memory `miniredis` fake, a 1000-goroutine concurrency
  test, and real-Redis p99 latency and benchmark runs gated by `REDIS_URL`.

Out of scope: everything the code does not implement — an in-process fallback
limiter, metrics or tracing export, caller-supplied or dynamically loaded Lua
scripts, and Redis administration (authentication, TLS, ACLs), which is
delegated to the go-redis options passed to `New`.

## Timeline

| Date | Event |
|---|---|
| 2026 | Repository created from the factory utility template. |

## Effort metrics

Measured values only; a value that has not been measured stays "pending measurement".

| Metric | Value |
|---|---|
| Tokens (input / output) | 2084043 / 161221 |
| Hours (human) | pending measurement |
| Cost (USD) | 1.1530 |

## Factory run u1301 (measured from API usage)

| Date (UTC) | Phase | Model | Batch | Input | Output | Cache write | Cache read | Cost (USD) |
|---|---|---|---|---|---|---|---|---|
| 2026-12-15 | generation | glm-5.3 | yes | 4008 | 108754 | 0 | 0 | 0.4841 |
| 2026-12-15 | fix-1 | glm-5.3 | no | 95478 | 3941 | 0 | 245568 | 0.2149 |
| 2026-12-15 | fix-3 | glm-5.3 | no | 131206 | 12921 | 0 | 413824 | 0.3481 |
| 2026-12-15 | audit | deepseek-v4.1-flash-1017 | no | 185172 | 26824 | 0 | 1003392 | 0.0938 |
| 2026-12-15 | docs | deepseek-v4.1-flash-1017 | no | 5395 | 8781 | 0 | 0 | 0.0122 |

Total: $1.1530. Prices: huawei line, as measured by its adapter. Providers serve the current version of each model id, so the date tells which version answered; versions, launch stages and price sources per line are in the factory's model register (docs/MODELS.md).

### Run summary

| Field | Value |
|---|---|
| Configuration | config-1 |
| Generation model | glm-5.3 |
| Generation effort | high |
| Fix rounds | 0 |
| Elapsed (queue to ready) | 179.2 min |

| Round | Gate results |
|---|---|
| 0 | format ok, vet failed, format ok, vet ok, security ok, semgrep ok, tests ok, docs ok, secrets ok, vulnerabilities ok, osv ok |
| 1 | format ok, vet ok, security ok, semgrep ok, tests ok, docs ok, secrets ok, vulnerabilities failed |
| 2 | format ok, vet ok, security ok, semgrep ok, tests ok, docs ok, secrets ok, vulnerabilities failed |
| 3 | format ok, vet ok, security ok, semgrep ok, tests ok, docs ok, secrets ok, vulnerabilities failed |
| 4 | format ok, vet ok, security ok, semgrep ok, tests ok, docs ok, secrets ok, vulnerabilities failed |
| 5 | run by hand on 2026-12-26, on Linux: every gate ok |
