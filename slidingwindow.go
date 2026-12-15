package goredisratelimiter

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

// slidingWindowScript keeps one ZSET per key whose members are the accepted
// requests, scored by their time in milliseconds. One execution removes
// expired members, checks the quota, records the request and returns
// {allowed, remaining, retry_after_ms, reset_ms}: a single round trip per
// decision.
const slidingWindowScript = `
local key       = KEYS[1]
local limit     = tonumber(ARGV[1])
local window_ms = tonumber(ARGV[2])
local now       = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])
local nonce     = ARGV[5]

redis.call('ZREMRANGEBYSCORE', key, 0, now - window_ms)
local count = redis.call('ZCARD', key)

local allowed = 0
local remaining = 0
local retry_after = 0

if count + requested <= limit then
	allowed = 1
	remaining = limit - count - requested
	for i = 1, requested do
		redis.call('ZADD', key, now, tostring(now) .. ':' .. nonce .. ':' .. tostring(i))
	end
	redis.call('PEXPIRE', key, window_ms + 1000)
else
	remaining = limit - count
	local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
	if #oldest == 2 then
		retry_after = math.ceil(tonumber(oldest[2]) + window_ms - now)
	else
		retry_after = window_ms
	end
	if retry_after < 1 then
		retry_after = 1
	end
end

local reset = 0
local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
if #oldest == 2 then
	reset = math.ceil(tonumber(oldest[2]) + window_ms - now)
	if reset < 0 then
		reset = 0
	end
end

return {allowed, remaining, retry_after, reset}
`

// memberCounter makes every accepted request a unique ZSET member.
var memberCounter atomic.Uint64

// processTag distinguishes this process from other replicas writing the
// same key, so members never collide.
var processTag = func() string {
	return strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}()

// nextNonce returns a process-unique token for one decision.
func nextNonce() string {
	return processTag + "-" + strconv.FormatUint(memberCounter.Add(1), 36)
}

// runSlidingWindow executes the sliding window script for one decision.
func (l *Limiter) runSlidingWindow(ctx context.Context, key string, cost int, now time.Time) (Result, error) {
	reply, err := l.script.Run(ctx, l.client, []string{key},
		l.cfg.Limit, l.cfg.Window.Milliseconds(), now.UnixMilli(), cost, nextNonce()).Result()
	if err != nil {
		return Result{}, err
	}
	return parseScriptReply(reply)
}
