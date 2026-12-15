package goredisratelimiter

import (
	"context"
	"time"
)

// tokenBucketScript refills a bucket stored as a HASH with the fields
// "tokens" and "ts" (last refill time in milliseconds). One execution
// checks the quota, consumes it and returns {allowed, remaining,
// retry_after_ms, reset_ms}, so a decision costs a single round trip.
const tokenBucketScript = `
local key       = KEYS[1]
local rate      = tonumber(ARGV[1])
local capacity  = tonumber(ARGV[2])
local now       = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])

local bucket = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(bucket[1])
local ts     = tonumber(bucket[2])
if tokens == nil then
	tokens = capacity
	ts = now
end
if now > ts then
	tokens = math.min(capacity, tokens + (now - ts) * rate / 1000)
end

local allowed = 0
local retry_after = 0
if tokens >= requested then
	tokens = tokens - requested
	allowed = 1
else
	retry_after = math.ceil((requested - tokens) * 1000 / rate)
end
local reset = math.ceil((capacity - tokens) * 1000 / rate)

redis.call('HSET', key, 'tokens', tokens, 'ts', now)
redis.call('PEXPIRE', key, reset + 1000)

return {allowed, math.floor(tokens), retry_after, reset}
`

// runTokenBucket executes the token bucket script for one decision.
func (l *Limiter) runTokenBucket(ctx context.Context, key string, cost int, now time.Time) (Result, error) {
	reply, err := l.script.Run(ctx, l.client, []string{key},
		l.cfg.Rate, l.cfg.Burst, now.UnixMilli(), cost).Result()
	if err != nil {
		return Result{}, err
	}
	return parseScriptReply(reply)
}
