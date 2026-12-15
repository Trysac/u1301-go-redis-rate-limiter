# Security

## Threat model

The limiter sits in front of application handlers and consumes untrusted
input: the client key, derived from request attributes an attacker may control
(headers, metadata), and the replies Redis returns. The assets are the
availability of the service behind the limiter (it must not be drowned) and
the Redis instance itself.

### Defended

- **Oversized keys.** Keys are rejected when blank or longer than
  `MaxKeyLength` (256 bytes) before Redis is contacted, so an attacker cannot
  balloon Redis memory with giant keys.
- **Key leakage through errors.** Key values never appear in error messages
  or statuses produced by this library.
- **Script injection.** The Lua scripts are fixed constants shipped with the
  library; no user input is ever interpolated into script source, only passed
  as `ARGV` values.
- **Key accumulation.** Every script sets a TTL on the keys it touches, so
  abandoned keys expire instead of accumulating.
- **Key-space mixing.** Keys are prefixed with `Config.Prefix` to keep them in
  their own keyspace.

### Not defended

- **A spoofable header chosen as key.** `HeaderKey` and `MetadataKey` read a
  single value and trim whitespace, but the library cannot tell whether the
  header or metadata key you picked is trustworthy. `ClientIPKey` and
  `PeerIPKey` use the transport-level address, not headers such as
  `X-Forwarded-For`; if you terminate a proxy in front of the service, derive
  the key from what the proxy guarantees.
- **Redis unavailability.** When Redis is down the limit is only as good as
  `Config.FailOpen`: `true` keeps the service available and the limit
  unenforced, `false` keeps the limit strict and rejects requests.
- **A compromised or reachable Redis instance.** Authenticate and encrypt the
  connection with the go-redis options (`Username`, `Password`, `TLSConfig`),
  and use a dedicated Redis user whose key-space permissions are limited to
  the limiter prefix where ACLs are available.

## Lua scripts

Each decision is one script execution (`EVALSHA`, with an `EVAL` fallback while
Redis does not yet know the script). Nothing but `ARGV` values crosses the
boundary between caller data and script source.

## Fail-open vs fail-closed

Availability-sensitive public endpoints usually fail open; billing- or
abuse-sensitive endpoints fail closed. The error is returned either way so the
caller can log it — the library never logs.

## Reporting

Report vulnerabilities privately through the repository's security advisory
feature; see [SECURITY.md](../SECURITY.md) for the policy.
