package goredisratelimiter_test

import (
	"context"
	"fmt"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

// Example uses an in-memory Redis so it runs anywhere; point redis.NewClient
// at your real Redis in production.
func Example() {
	mr, err := miniredis.Run()
	if err != nil {
		fmt.Println("could not start the in-memory Redis:", err)
		return
	}
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()

	limiter, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     2,
		Window:    time.Minute,
	})
	if err != nil {
		fmt.Println("configuration error:", err)
		return
	}
	for i := 0; i < 3; i++ {
		res, err := limiter.Allow(context.Background(), "client-1", 1)
		if err != nil {
			fmt.Println("redis error:", err)
			continue
		}
		fmt.Printf("allowed=%v remaining=%d\n", res.Allowed, res.Remaining)
	}
	// Output:
	// allowed=true remaining=1
	// allowed=true remaining=0
	// allowed=false remaining=0
}
