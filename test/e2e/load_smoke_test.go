//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

const (
	defaultLoadRequests = 80
	defaultLoadWorkers  = 8
	defaultLoadP95Ms    = 2000
)

func loadEnvInt(t *testing.T, key string, fallback int) int {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		t.Fatalf("%s must be a positive integer, got %q", key, raw)
	}
	return value
}

// TestLoadSmoke is the fast CI load check: one authenticated user, a bounded burst
// of profile reads and a latency budget. It runs inside the existing E2E job (make e2e)
// against the same isolated API; scheduled soak/failure drill procedures are documented
// in docs/user/deploy/34-reliability-verification.md.
func TestLoadSmoke(t *testing.T) {
	_ = godotenv.Load("../../.env")

	db := openDatabase(t)
	seedFixtures(t, db)

	c := newClient()
	waitForReady(t, c)

	email := fmt.Sprintf("load-%s@example.com", uuid.NewString()[:8])
	t.Cleanup(func() { clearLoadRateLimitKeys(t) })
	res := c.call(t, http.MethodPost, "/register", map[string]any{
		"email":    email,
		"password": testPassword,
	}, "")
	c.expect(t, res, http.StatusCreated, "load register")

	userID := lookupUserID(t, db, email)
	token := verificationToken(t, userID)
	res = c.call(t, http.MethodGet, "/verify-email?token="+url.QueryEscape(token), nil, "")
	c.expect(t, res, http.StatusOK, "load verify email")

	res = c.call(t, http.MethodPost, "/login", map[string]any{
		"email":    email,
		"password": testPassword,
	}, "")
	c.expect(t, res, http.StatusOK, "load login")
	accessToken := mustString(t, res.body, "access_token", "load login")

	total := loadEnvInt(t, "LOAD_REQUESTS", defaultLoadRequests)
	workers := loadEnvInt(t, "LOAD_WORKERS", defaultLoadWorkers)
	if workers > total {
		workers = total
	}
	budget := time.Duration(loadEnvInt(t, "LOAD_P95_BUDGET_MS", defaultLoadP95Ms)) * time.Millisecond
	endpoints := []string{"/profile", "/activity-logs", "/sessions", "/activity-logs/event-types"}

	jobs := make(chan struct{}, total)
	for i := 0; i < total; i++ {
		jobs <- struct{}{}
	}
	close(jobs)

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		latencies []time.Duration
		failures  []string
	)
	start := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			requestIndex := 0
			for range jobs {
				endpoint := endpoints[requestIndex%len(endpoints)]
				requestIndex++
				reqStart := time.Now()
				req, err := http.NewRequest(http.MethodGet, c.baseURL+endpoint, nil)
				if err == nil {
					req.Header.Set("X-App-ID", c.appID)
					req.Header.Set("Authorization", "Bearer "+accessToken)
				}
				var failure string
				if err != nil {
					failure = fmt.Sprintf("build request: %v", err)
				} else {
					resp, requestErr := c.http.Do(req)
					if requestErr != nil {
						failure = fmt.Sprintf("request: %v", requestErr)
					} else {
						_, _ = io.Copy(io.Discard, resp.Body)
						_ = resp.Body.Close()
						if resp.StatusCode != http.StatusOK {
							failure = fmt.Sprintf("status %d", resp.StatusCode)
						}
					}
				}

				mu.Lock()
				if failure != "" {
					failures = append(failures, failure)
				} else {
					latencies = append(latencies, time.Since(reqStart))
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	if len(failures) > 0 {
		t.Fatalf("load smoke: %d/%d requests failed; first failure: %s", len(failures), total, failures[0])
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[int(float64(len(latencies)-1)*0.95)]
	if p95 > budget {
		t.Fatalf("load smoke: p95 %s exceeded budget %s (%d requests, %d workers)", p95, budget, total, workers)
	}
	t.Logf("load smoke: %d authenticated requests across profile/activity/session endpoints, %d workers, elapsed=%s, p95=%s, budget=%s",
		total, workers, elapsed, p95, budget)
}

// clearLoadRateLimitKeys removes the per-IP registration/login counters consumed by this
// smoke test so the shared E2E database/IP does not starve later lifecycle tests (which
// legitimately exercise /register and /login).
func clearLoadRateLimitKeys(t *testing.T) {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{
		Addr:     env("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       0,
	})
	defer rdb.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, pattern := range []string{"rl:api:register:*", "rl:api:login:*"} {
		var cursor uint64
		for {
			keys, next, err := rdb.Scan(ctx, cursor, pattern, 100).Result()
			if err != nil {
				t.Logf("load smoke cleanup: scan %s: %v", pattern, err)
				return
			}
			if len(keys) > 0 {
				_ = rdb.Del(ctx, keys...).Err()
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}
	}
}
