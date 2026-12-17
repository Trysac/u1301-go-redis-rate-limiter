# Rate limit decisions run as single atomic Lua scripts in Redis

Status: accepted (generated, pending human review)

## Context

Services running several replicas need one shared request limit per client. In-process limiters let each replica allow the full quota, and naive Redis INCR counters race under load because the read and the increment are separate round trips.

## Decision

Every decision, token bucket and sliding window alike, is one Lua script executed with EVALSHA (EVAL fallback until cached) through go-redis redis.Script, returning allowed, remaining, retry-after and reset in a single reply. The scripts keep their state in one HASH (bucket) or one ZSET (window) per key and set their own TTL. The client key is pluggable (client IP, HTTP header, gRPC metadata or peer) and Redis failures follow a configurable fail-open or fail-closed policy, with the error always returned for observability.

## Consequences

One round trip per decision after the script is cached, and the check-and-consume step is atomic, so 1000 concurrent callers against one key never exceed the limit. State is ephemeral and rebuilt from an empty bucket or window after a TTL expiry, which only ever widens the quota temporarily. Tests run against an in-memory Redis fake (miniredis) by default and against a real Redis when REDIS_URL is set; the p99 latency check and benchmarks need a real local Redis and skip with a warning otherwise. Runtime dependencies are github.com/redis/go-redis/v9 and google.golang.org/grpc; github.com/alicebob/miniredis/v2 is a dev-only test dependency.
