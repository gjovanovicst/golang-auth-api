// Package redistest swaps the shared Redis client in tests, either for a real server or for
// one that fails every command. It is imported only by _test.go files.
package redistest

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/redis"
	goredis "github.com/go-redis/redis/v8"
)

func swap(t testing.TB, client *goredis.Client) (restore func()) {
	t.Helper()
	previous := redis.Rdb
	redis.Rdb = client
	restored := false
	restore = func() {
		if !restored {
			restored = true
			redis.Rdb = previous
			_ = client.Close()
		}
	}
	t.Cleanup(restore)
	return restore
}

// Connect points the shared client at REDIS_ADDR until the test ends. The test is skipped
// when REDIS_ADDR is not set, and fails when it is set but does not answer.
func Connect(t testing.TB) {
	t.Helper()
	addr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if addr == "" {
		t.Skip("REDIS_ADDR is not set; skipping shared Redis test")
	}
	client := goredis.NewClient(&goredis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD")})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("REDIS_ADDR is set but Redis does not answer: %v", err)
	}
	swap(t, client)
}

// Break simulates a Redis outage: connections are accepted and dropped, so every command
// fails. The returned function ends the outage and restores the previous client.
func Break(t testing.TB) (recoverRedis func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return swap(t, goredis.NewClient(&goredis.Options{Addr: listener.Addr().String()}))
}
