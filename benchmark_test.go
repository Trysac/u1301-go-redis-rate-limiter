package goredisratelimiter_test

import (
	"context"
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

// realRedisClient returns a client for the Redis named by REDIS_URL, or skips
// with a visible warning when the variable is unset or the server is down.
func realRedisClient(tb testing.TB) *redis.Client {
	tb.Helper()
	url := os.Getenv("REDIS_URL")
	if url == "" {
		tb.Skip("warning: REDIS_URL is not set; start a local Redis and set REDIS_URL to run this check")
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		tb.Fatalf("REDIS_URL is not a valid Redis URL: %v", err)
	}
	client := redis.NewClient(opt)
	tb.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		tb.Skipf("warning: REDIS_URL is set but Redis is unreachable, skipping: %v", err)
	}
	return client
}

// TestAddedLatencyP99Under1ms documents the added latency of one decision
// against a real local Redis: the p99 must stay under 1 ms.
func TestAddedLatencyP99Under1ms(t *testing.T) {
	client := realRedisClient(t)
	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.TokenBucket,
		Rate:      1000,
		Burst:     1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 50; i++ { // warm up: load the script and the connection
		if _, err := limiter.Allow(ctx, "warmup", 1); err != nil {
			t.Fatal(err)
		}
	}
	const samples = 2000
	latencies := make([]time.Duration, 0, samples)
	for i := 0; i < samples; i++ {
		key := "bench-" + strconv.Itoa(i%64)
		start := time.Now()
		if _, err := limiter.Allow(ctx, key, 1); err != nil {
			t.Fatal(err)
		}
		latencies = append(latencies, time.Since(start))
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p99 := latencies[(len(latencies)*99)/100]
	t.Logf("p99 added latency over %d decisions: %v", samples, p99)
	if p99 >= time.Millisecond {
		t.Fatalf("p99 added latency %v exceeds the 1 ms budget", p99)
	}
}

func benchmarkAllow(b *testing.B, cfg goredisratelimiter.Config) {
	client := realRedisClient(b)
	limiter, err := goredisratelimiter.New(client, cfg)
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 20; i++ { // warm up so the script is cached
		if _, err := limiter.Allow(ctx, "warmup", 1); err != nil {
			b.Fatal(err)
		}
	}
	latencies := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := "bench-" + strconv.Itoa(i%64)
		start := time.Now()
		if _, err := limiter.Allow(ctx, key, 1); err != nil {
			b.StopTimer()
			b.Fatal(err)
		}
		latencies = append(latencies, time.Since(start))
	}
	b.StopTimer()
	if len(latencies) == 0 {
		return
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p99 := latencies[(len(latencies)-1)*99/100]
	b.ReportMetric(float64(p99.Nanoseconds())/1e3, "p99-\u00b5s")
}

// BenchmarkAllowTokenBucket measures the added latency of one token bucket
// decision against a real Redis; it is skipped with a warning without one.
func BenchmarkAllowTokenBucket(b *testing.B) {
	benchmarkAllow(b, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.TokenBucket,
		Rate:      1000,
		Burst:     1000,
	})
}

// BenchmarkAllowSlidingWindow measures the added latency of one sliding
// window decision against a real Redis; it is skipped with a warning without
// one.
func BenchmarkAllowSlidingWindow(b *testing.B) {
	benchmarkAllow(b, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1000,
		Window:    time.Minute,
	})
}
