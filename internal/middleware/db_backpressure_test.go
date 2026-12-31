package middleware

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakeDBStatsProvider struct {
	stats sql.DBStats
}

func (f *fakeDBStatsProvider) Stats() sql.DBStats { return f.stats }

func backpressureRouter(pool DBStatsProvider, cfg DBBackpressureConfig) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(DBBackpressureMiddleware(pool, cfg))
	r.GET("/profile", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/livez", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/readyz", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/metrics", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func TestDBBackpressureConfigValidation(t *testing.T) {
	if _, err := ParseDBBackpressureConfig("bogus", 80, 5); err == nil {
		t.Fatal("invalid mode was accepted")
	}
	if _, err := ParseDBBackpressureConfig("reject", 0, 5); err == nil {
		t.Fatal("zero threshold was accepted")
	}
	if _, err := ParseDBBackpressureConfig("reject", 101, 5); err == nil {
		t.Fatal("threshold above 100 was accepted")
	}
	if _, err := ParseDBBackpressureConfig("reject", 80, 0); err == nil {
		t.Fatal("zero retry-after was accepted")
	}
	cfg, err := ParseDBBackpressureConfig("REJECT", 80, 5)
	if err != nil {
		t.Fatalf("valid config: %v", err)
	}
	if cfg.Mode != DBBackpressureReject || cfg.ThresholdPercent != 80 || cfg.RetryAfter.Seconds() != 5 {
		t.Fatalf("parsed config = %+v", cfg)
	}
}

func TestDBBackpressureRejectsAtThreshold(t *testing.T) {
	pool := &fakeDBStatsProvider{stats: sql.DBStats{MaxOpenConnections: 10, InUse: 8}}
	cfg := DBBackpressureConfig{Mode: DBBackpressureReject, ThresholdPercent: 80, RetryAfter: 5 * time.Second}
	r := backpressureRouter(pool, cfg)

	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.Code)
	}
	if got := res.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want 5", got)
	}

	pool.stats.InUse = 7
	res = httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("below-threshold status = %d, want 200", res.Code)
	}
}

func TestDBBackpressureSkipsProbesAndOffMode(t *testing.T) {
	saturated := sql.DBStats{MaxOpenConnections: 10, InUse: 10}
	cfg := DBBackpressureConfig{Mode: DBBackpressureReject, ThresholdPercent: 80, RetryAfter: 5 * time.Second}
	r := backpressureRouter(&fakeDBStatsProvider{stats: saturated}, cfg)
	for _, path := range []string{"/livez", "/readyz", "/health", "/metrics"} {
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200 while pool is saturated", path, res.Code)
		}
	}

	off := backpressureRouter(&fakeDBStatsProvider{stats: saturated}, DBBackpressureConfig{Mode: DBBackpressureOff, ThresholdPercent: 80, RetryAfter: 5 * time.Second})
	res := httptest.NewRecorder()
	off.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("off-mode status = %d, want 200", res.Code)
	}

	unlimited := backpressureRouter(&fakeDBStatsProvider{stats: sql.DBStats{InUse: 100}}, cfg)
	res = httptest.NewRecorder()
	unlimited.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("unlimited-pool status = %d, want 200", res.Code)
	}
}
