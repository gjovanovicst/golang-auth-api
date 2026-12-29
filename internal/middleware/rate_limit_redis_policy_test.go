package middleware

import (
	"net/http"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/redis"
)

func TestRateLimitRedisFailureModeValidation(t *testing.T) {
	oldMode := RateLimitRedisFailureMode()
	defer func() { _ = SetRateLimitRedisFailureMode(oldMode) }()

	if err := SetRateLimitRedisFailureMode("bogus"); err == nil {
		t.Fatal("invalid mode was accepted")
	}
	if err := SetRateLimitRedisFailureMode("FAIL_CLOSED"); err != nil {
		t.Fatalf("case-insensitive fail_closed: %v", err)
	}
	if got := RateLimitRedisFailureMode(); got != RateLimitRedisFailClosed {
		t.Fatalf("mode = %q, want %q", got, RateLimitRedisFailClosed)
	}
	if err := SetRateLimitRedisFailureMode(""); err != nil {
		t.Fatalf("empty mode: %v", err)
	}
	if got := RateLimitRedisFailureMode(); got != RateLimitRedisFallback {
		t.Fatalf("mode = %q, want fallback default", got)
	}
}

func TestRateLimitRedisUnavailablePolicy(t *testing.T) {
	oldMode := RateLimitRedisFailureMode()
	oldRDB := redis.Rdb
	defer func() {
		redis.Rdb = oldRDB
		_ = SetRateLimitRedisFailureMode(oldMode)
	}()
	redis.Rdb = nil

	// Default policy: preserve protection with the per-instance fallback.
	if err := SetRateLimitRedisFailureMode(RateLimitRedisFallback); err != nil {
		t.Fatal(err)
	}
	clearRateLimitState("test:redisdown")
	fallbackRouter := newTestRouter(RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "test:redisdown",
		MaxAttempts: 1,
		Window:      time.Minute,
	}))
	if got := doRequest(fallbackRouter).Code; got != http.StatusOK {
		t.Fatalf("fallback first request status = %d, want 200", got)
	}
	if got := doRequest(fallbackRouter).Code; got != http.StatusTooManyRequests {
		t.Fatalf("fallback second request status = %d, want 429", got)
	}

	// fail_closed: do not serve auth traffic without shared throttling.
	if err := SetRateLimitRedisFailureMode(RateLimitRedisFailClosed); err != nil {
		t.Fatal(err)
	}
	clearRateLimitState("test:redisdown")
	failClosedRouter := newTestRouter(RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "test:redisdown",
		MaxAttempts: 1,
		Window:      time.Minute,
	}))
	if got := doRequest(failClosedRouter).Code; got != http.StatusServiceUnavailable {
		t.Fatalf("fail_closed request status = %d, want 503", got)
	}
}
