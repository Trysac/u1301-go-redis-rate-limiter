package goredisratelimiter_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

// testRedisAddr returns the address of a Redis server for tests. By default
// an in-memory miniredis fake is started; when REDIS_URL is set the tests run
// against that real Redis instead, and skip with a visible warning when it is
// unreachable.
func testRedisAddr(t *testing.T) string {
	t.Helper()
	if url := os.Getenv("REDIS_URL"); url != "" {
		opt, err := redis.ParseURL(url)
		if err != nil {
			t.Fatalf("REDIS_URL is not a valid Redis URL: %v", err)
		}
		probe := redis.NewClient(opt)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := probe.Ping(ctx).Err(); err != nil {
			probe.Close()
			t.Skipf("warning: REDIS_URL is set but Redis is unreachable, skipping: %v", err)
		}
		probe.Close()
		return opt.Addr
	}
	mr := miniredis.RunT(t)
	return mr.Addr()
}

// newTestClient returns a connected client cleaned up with the test.
func newTestClient(t *testing.T) *redis.Client {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: testRedisAddr(t)})
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// newClosedClient returns a client whose Redis server is gone, so every
// command fails; used to exercise the fail-open and fail-closed policies.
func newClosedClient(t *testing.T) *redis.Client {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("could not start miniredis: %v", err)
	}
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	mr.Close()
	return client
}

// newTestLimiter builds a limiter against the test Redis.
func newTestLimiter(t *testing.T, cfg goredisratelimiter.Config) *goredisratelimiter.Limiter {
	t.Helper()
	limiter, err := goredisratelimiter.New(newTestClient(t), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return limiter
}
