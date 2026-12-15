# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Added a distributed Redis rate limiter: token bucket and sliding window decisions run as single atomic Lua scripts returning allowed, remaining and retry-after; net/http middleware answers 429 with `Retry-After` and `RateLimit-*` headers; gRPC unary and stream interceptors return `codes.ResourceExhausted`; keys are pluggable (client IP, header, gRPC metadata) and Redis errors follow a configurable fail-open or fail-closed policy.
- Initial project structure from the factory utility template.
