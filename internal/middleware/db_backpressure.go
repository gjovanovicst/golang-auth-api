package middleware

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/metrics"
)

// DB pool backpressure modes. off preserves the previous behavior (requests wait for a
// connection); reject returns 503 with Retry-After once the pool is at the threshold.
const (
	DBBackpressureOff    = "off"
	DBBackpressureReject = "reject"
)

// DBBackpressureConfig controls the optional pre-handler pool saturation guard.
type DBBackpressureConfig struct {
	Mode             string
	ThresholdPercent int
	RetryAfter       time.Duration
}

// DBStatsProvider is implemented by *sql.DB. It keeps the middleware testable without a
// live database.
type DBStatsProvider interface {
	Stats() sql.DBStats
}

// ParseDBBackpressureConfig validates the DB_POOL_BACKPRESSURE_* environment values.
// Empty mode selects the compatibility default off.
func ParseDBBackpressureConfig(mode string, thresholdPercent, retryAfterSeconds int) (DBBackpressureConfig, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = DBBackpressureOff
	}
	if mode != DBBackpressureOff && mode != DBBackpressureReject {
		return DBBackpressureConfig{}, fmt.Errorf("DB_POOL_BACKPRESSURE_MODE must be %q or %q", DBBackpressureOff, DBBackpressureReject)
	}
	if thresholdPercent < 1 || thresholdPercent > 100 {
		return DBBackpressureConfig{}, fmt.Errorf("DB_POOL_BACKPRESSURE_THRESHOLD_PERCENT must be between 1 and 100")
	}
	if retryAfterSeconds < 1 {
		return DBBackpressureConfig{}, fmt.Errorf("DB_POOL_BACKPRESSURE_RETRY_AFTER_SECONDS must be a positive integer")
	}
	return DBBackpressureConfig{
		Mode:             mode,
		ThresholdPercent: thresholdPercent,
		RetryAfter:       time.Duration(retryAfterSeconds) * time.Second,
	}, nil
}

// DBBackpressureMiddleware rejects requests before they queue indefinitely on a saturated
// database connection pool. It is a no-op when mode is off, when the pool has no configured
// MaxOpenConnections, or on probe/metrics paths. The check is intentionally conservative:
// it only rejects once InUse reaches the configured percentage of the pool cap.
func DBBackpressureMiddleware(pool DBStatsProvider, cfg DBBackpressureConfig) gin.HandlerFunc {
	if pool == nil || cfg.Mode != DBBackpressureReject {
		return func(c *gin.Context) { c.Next() }
	}

	return func(c *gin.Context) {
		switch c.Request.URL.Path {
		case "/livez", "/readyz", "/health", "/metrics":
			c.Next()
			return
		}

		stats := pool.Stats()
		if stats.MaxOpenConnections > 0 {
			threshold := int(math.Ceil(float64(stats.MaxOpenConnections) * float64(cfg.ThresholdPercent) / 100))
			if threshold < 1 {
				threshold = 1
			}
			if stats.InUse >= threshold {
				metrics.DBPoolBackpressureRejectionsTotal.Inc()
				c.Header("Retry-After", strconv.FormatInt(int64(cfg.RetryAfter/time.Second), 10))
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
					"error": "Database connection pool is saturated. Please retry shortly.",
				})
				return
			}
		}

		c.Next()
	}
}
