package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/metrics"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// RateLimitOverrideFunc returns the per-minute override for an application and limiter
// class, or 0 when the compiled-in default applies. It is injected at startup (see
// internal/ratelimit) so middleware does not depend on the database.
type RateLimitOverrideFunc func(appID uuid.UUID, class string) int

var rateLimitOverride RateLimitOverrideFunc

// Redis failure policies for rate limiting. The default preserves the historical
// per-instance in-memory fallback; fail_closed rejects requests while Redis is
// unavailable so a Redis outage cannot remove shared throttling.
const (
	RateLimitRedisFallback   = "fallback"
	RateLimitRedisFailClosed = "fail_closed"
)

var rateLimitRedisFailureMode atomic.Value

// SetRateLimitRedisFailureMode validates and installs the Redis failure policy.
// Empty input selects the default fallback policy.
func SetRateLimitRedisFailureMode(mode string) error {
	switch strings.TrimSpace(strings.ToLower(mode)) {
	case "", RateLimitRedisFallback:
		rateLimitRedisFailureMode.Store(RateLimitRedisFallback)
	case RateLimitRedisFailClosed:
		rateLimitRedisFailureMode.Store(RateLimitRedisFailClosed)
	default:
		return fmt.Errorf("RATE_LIMIT_REDIS_FAILURE_MODE must be %q or %q", RateLimitRedisFallback, RateLimitRedisFailClosed)
	}
	return nil
}

// RateLimitRedisFailureMode returns the active Redis failure policy.
func RateLimitRedisFailureMode() string {
	if mode, ok := rateLimitRedisFailureMode.Load().(string); ok && mode != "" {
		return mode
	}
	return RateLimitRedisFallback
}

// SetRateLimitOverrides installs the per-application resolver. Passing nil disables
// overrides, which is the behaviour when no resolver is wired.
func SetRateLimitOverrides(fn RateLimitOverrideFunc) {
	rateLimitOverride = fn
}

// RateLimitClass maps a limiter key prefix onto the class an application may override:
//
//	login    -> api:login
//	register -> api:register
//	2fa      -> api:2fa-verify, api:passkey-2fa
//	api      -> every other api:* limiter (refresh, forgot/reset password, resend, magic
//	            link, SSO token, passkey login)
//
// GUI and OIDC limiters always keep their defaults: they are not tied to a single
// application's traffic.
func RateLimitClass(keyPrefix string) string {
	switch keyPrefix {
	case "api:login":
		return "login"
	case "api:register":
		return "register"
	case "api:2fa-verify", "api:passkey-2fa":
		return "2fa"
	}
	if strings.HasPrefix(keyPrefix, "api:") {
		return "api"
	}
	return ""
}

// effectiveRateLimitConfig applies a per-application override, if one is configured and
// the request carries an app context. An override replaces the limit with "N requests
// per 60 seconds" for that limiter; lockout thresholds stay as configured.
func effectiveRateLimitConfig(c *gin.Context, cfg RateLimitConfig) RateLimitConfig {
	if rateLimitOverride == nil {
		return cfg
	}
	class := RateLimitClass(cfg.KeyPrefix)
	if class == "" {
		return cfg
	}
	raw, ok := c.Get(AppIDKey)
	if !ok {
		return cfg
	}
	appID, ok := raw.(uuid.UUID)
	if !ok {
		return cfg
	}

	perMinute := rateLimitOverride(appID, class)
	if perMinute <= 0 {
		return cfg
	}

	cfg.MaxAttempts = int64(perMinute)
	cfg.Window = time.Minute
	return cfg
}

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

// RateLimitConfig defines the behaviour of a single rate-limit middleware
// instance. Each route (or group) can have its own config.
type RateLimitConfig struct {
	// KeyPrefix is prepended to every Redis / in-memory key so that
	// different limiters don't collide. Example: "api:login", "api:register".
	KeyPrefix string

	// KeyFunc extracts the rate-limit key from a request. When nil the
	// default is ClientIP. For login endpoints you typically want
	// IP + email to avoid one attacker locking out a whole IP range.
	KeyFunc func(c *gin.Context) string

	// MaxAttempts is the number of requests allowed inside Window before
	// the soft limit kicks in.
	MaxAttempts int64

	// Window is the sliding window duration for MaxAttempts.
	Window time.Duration

	// LockoutThreshold is the cumulative attempt count (within the window)
	// that triggers a hard lockout. Set to 0 to disable lockouts entirely.
	LockoutThreshold int64

	// LockoutDuration is how long the hard lockout lasts.
	LockoutDuration time.Duration

	// UseContextKey — if true the middleware does NOT abort the request.
	// Instead it stores the error message in c.Set(web.RateLimitErrorKey, msg)
	// and calls c.Next(), letting the downstream handler decide how to
	// render the error (useful for HTML/HTMX GUI routes).
	// When false (default) the middleware aborts with a JSON 429 response.
	UseContextKey bool
}

// ---------------------------------------------------------------------------
// In-memory fallback store
// ---------------------------------------------------------------------------

// memEntry tracks attempts and optional lockout expiry for one key.
type memEntry struct {
	mu       sync.Mutex
	count    int64
	windowAt time.Time // when the current window started
	lockedAt time.Time // zero value means not locked
	lockExp  time.Time // when the lockout expires
}

// memStore is a process-local fallback used when Redis is unavailable.
// Because it lives in-process it is NOT shared across multiple pods, but
// it still provides per-instance protection against brute-force attacks.
type memStore struct {
	entries sync.Map // map[string]*memEntry
}

var fallback = &memStore{}

func init() {
	// Register the in-memory clear function so other packages (like admin)
	// can clear fallback counters without importing middleware directly.
	web.ClearRateLimitFallback = MemClearAttempts

	// Periodic cleanup goroutine — removes expired entries every 60s.
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			now := time.Now()
			fallback.entries.Range(func(key, value any) bool {
				e := value.(*memEntry)
				e.mu.Lock()
				windowExpired := now.Sub(e.windowAt) > 5*time.Minute // generous grace
				lockExpired := e.lockedAt.IsZero() || now.After(e.lockExp)
				e.mu.Unlock()
				if windowExpired && lockExpired {
					fallback.entries.Delete(key)
				}
				return true
			})
		}
	}()
}

// getOrCreate returns the entry for key, creating it if necessary.
func (s *memStore) getOrCreate(key string) *memEntry {
	val, _ := s.entries.LoadOrStore(key, &memEntry{})
	return val.(*memEntry)
}

// ---------------------------------------------------------------------------
// In-memory rate-limit logic (mirrors Redis logic exactly)
// ---------------------------------------------------------------------------

func memIsLocked(e *memEntry) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lockedAt.IsZero() {
		return false
	}
	if time.Now().After(e.lockExp) {
		// Lockout expired — clear it.
		e.lockedAt = time.Time{}
		e.lockExp = time.Time{}
		return false
	}
	return true
}

func memGetAttempts(e *memEntry, window time.Duration) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Since(e.windowAt) > window {
		// Window expired — reset.
		e.count = 0
		e.windowAt = time.Now()
	}
	return e.count
}

// memIncr increments the attempt count for the current window, returning the
// new count. If the window has expired it resets before incrementing.
func memIncr(e *memEntry, window time.Duration) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.windowAt.IsZero() || time.Since(e.windowAt) > window {
		e.count = 0
		e.windowAt = time.Now()
	}
	e.count++
	return e.count
}

func memSetLockout(e *memEntry, dur time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lockedAt = time.Now()
	e.lockExp = time.Now().Add(dur)
}

// MemClearAttempts is exported so that login-success handlers can clear the
// in-memory counters just like they call redis.ClearLoginAttempts.
func MemClearAttempts(keyPrefix, identifier string) {
	fullKey := keyPrefix + ":" + identifier
	fallback.entries.Delete(fullKey)
}

// ---------------------------------------------------------------------------
// Generic Rate-Limit Middleware
// ---------------------------------------------------------------------------

// RateLimitMiddleware returns a Gin middleware that enforces the given config.
//
// It attempts to use Redis first. On a Redis error it either falls back to the
// process-local in-memory store (fallback) or rejects the request (fail_closed),
// according to RATE_LIMIT_REDIS_FAILURE_MODE.
func RateLimitMiddleware(cfg RateLimitConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := effectiveRateLimitConfig(c, cfg)

		// Determine the rate-limit key.
		var identifier string
		if cfg.KeyFunc != nil {
			identifier = cfg.KeyFunc(c)
		} else {
			identifier = c.ClientIP()
		}

		attemptsKey := fmt.Sprintf("rl:%s:attempts:%s", cfg.KeyPrefix, identifier)
		lockoutKey := fmt.Sprintf("rl:%s:lockout:%s", cfg.KeyPrefix, identifier)

		// ---------------------------------------------------------------
		// Try Redis first
		// ---------------------------------------------------------------
		if redisOK := tryRedis(c, cfg, attemptsKey, lockoutKey); redisOK {
			return // Redis handled it (either allowed or rate-limited).
		}

		// ---------------------------------------------------------------
		// Fallback to in-memory
		// ---------------------------------------------------------------
		tryMemory(c, cfg, cfg.KeyPrefix+":"+identifier)
	}
}

// handleRedisFailure applies the configured failure policy after a Redis error.
// It returns true when the request was already handled (fail_closed) and false
// when the caller should use the in-memory fallback.
func handleRedisFailure(c *gin.Context, cfg RateLimitConfig, operation string, err error) bool {
	metrics.RateLimitRedisErrorsTotal.WithLabelValues(cfg.KeyPrefix).Inc()
	if RateLimitRedisFailureMode() == RateLimitRedisFailClosed {
		metrics.RateLimitFailClosedRejectionsTotal.WithLabelValues(cfg.KeyPrefix).Inc()
		log.Printf("[rate-limit] Redis error during %s for limiter %s: %v — fail-closed policy, rejecting request", operation, cfg.KeyPrefix, err)
		msg := "Rate limiting is temporarily unavailable. Please try again later."
		if cfg.UseContextKey {
			c.Set(web.RateLimitErrorKey, msg)
			c.Next()
			return true
		}
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": msg})
		return true
	}

	metrics.RateLimitFallbacksTotal.WithLabelValues(cfg.KeyPrefix).Inc()
	log.Printf("[rate-limit] Redis error during %s for limiter %s: %v — falling back to in-memory", operation, cfg.KeyPrefix, err)
	return false
}

// tryRedis performs the full rate-limit check via Redis. Returns true if it
// was able to complete (whether allowed or rate-limited). Returns false if
// a Redis error occurred and the caller should fall back to in-memory.
func tryRedis(c *gin.Context, cfg RateLimitConfig, attemptsKey, lockoutKey string) bool {
	if redis.Rdb == nil {
		return handleRedisFailure(c, cfg, "client", fmt.Errorf("Redis client is not configured"))
	}

	ctx := c.Request.Context()

	// 1. Check hard lockout
	if cfg.LockoutThreshold > 0 {
		val, err := redis.Rdb.Get(ctx, lockoutKey).Result()
		if err != nil && err.Error() != "redis: nil" {
			return handleRedisFailure(c, cfg, "lockout", err)
		}
		if val == "locked" {
			rejectRequest(c, cfg, "Too many failed attempts. Please try again later.")
			return true
		}
	}

	// 2. Check soft limit (current window)
	countStr, err := redis.Rdb.Get(ctx, attemptsKey).Result()
	if err != nil && err.Error() != "redis: nil" {
		return handleRedisFailure(c, cfg, "attempts", err)
	}
	var currentCount int64
	if countStr != "" {
		if _, err := fmt.Sscanf(countStr, "%d", &currentCount); err != nil {
			log.Printf("[rate-limit] Failed to parse attempt count %q: %v", countStr, err)
		}
	}
	if currentCount >= cfg.MaxAttempts {
		rejectRequest(c, cfg, "Too many requests. Please wait a moment before trying again.")
		return true
	}

	// 3. Increment
	newCount, err := redis.Rdb.Incr(ctx, attemptsKey).Result()
	if err != nil {
		return handleRedisFailure(c, cfg, "increment", err)
	}
	// Set TTL on first increment
	if newCount == 1 {
		redis.Rdb.Expire(ctx, attemptsKey, cfg.Window)
	}

	// 4. Check hard lockout threshold
	if cfg.LockoutThreshold > 0 && newCount >= cfg.LockoutThreshold {
		redis.Rdb.Set(ctx, lockoutKey, "locked", cfg.LockoutDuration)
		rejectRequest(c, cfg, "Too many failed attempts. Your access has been temporarily locked.")
		return true
	}

	c.Next()
	return true
}

// tryMemory performs the full rate-limit check using the in-memory store.
func tryMemory(c *gin.Context, cfg RateLimitConfig, fullKey string) {
	entry := fallback.getOrCreate(fullKey)

	// 1. Check hard lockout
	if cfg.LockoutThreshold > 0 && memIsLocked(entry) {
		rejectRequest(c, cfg, "Too many failed attempts. Please try again later.")
		return
	}

	// 2. Check soft limit
	if memGetAttempts(entry, cfg.Window) >= cfg.MaxAttempts {
		rejectRequest(c, cfg, "Too many requests. Please wait a moment before trying again.")
		return
	}

	// 3. Increment
	newCount := memIncr(entry, cfg.Window)

	// 4. Check hard lockout threshold
	if cfg.LockoutThreshold > 0 && newCount >= cfg.LockoutThreshold {
		memSetLockout(entry, cfg.LockoutDuration)
		rejectRequest(c, cfg, "Too many failed attempts. Your access has been temporarily locked.")
		return
	}

	c.Next()
}

// rejectRequest either aborts with JSON 429 or sets a context key, depending
// on the config.
func rejectRequest(c *gin.Context, cfg RateLimitConfig, msg string) {
	metrics.RateLimitRejectionsTotal.WithLabelValues(cfg.KeyPrefix).Inc()
	if cfg.UseContextKey {
		// GUI mode: let the downstream handler render the error.
		c.Set(web.RateLimitErrorKey, msg)
		c.Next()
		return
	}
	// API mode: abort with JSON.
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error": msg,
	})
}

// ---------------------------------------------------------------------------
// GUI Login Rate Limiter (preserves existing behaviour, uses generic internals)
// ---------------------------------------------------------------------------

// LoginRateLimitMiddleware enforces rate limiting on the admin GUI login endpoint.
//
// This is a convenience wrapper around RateLimitMiddleware with:
//   - 5 attempts per 60-second window per IP
//   - Hard lockout after 10 consecutive attempts for 15 minutes
//   - Errors stored in context key (GUI-mode) so the login handler renders them
//
// A successful login should call redis.ClearLoginAttempts(ip) AND
// middleware.MemClearAttempts("gui:login", ip) to reset both stores.
func LoginRateLimitMiddleware() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "gui:login",
		MaxAttempts:      5,
		Window:           60 * time.Second,
		LockoutThreshold: 10,
		LockoutDuration:  15 * time.Minute,
		UseContextKey:    true,
	})
}

// ---------------------------------------------------------------------------
// Pre-built configs for public API routes (used in Task 6)
// ---------------------------------------------------------------------------

// APILoginRateLimit — 15 requests/min per IP, lockout after 30.
// This is a secondary safety net against volumetric attacks from a single IP.
// Per-account lockout (BruteForceService, default threshold 5) fires first
// for targeted credential-guessing attacks.
func APILoginRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix: "api:login",
		KeyFunc: func(c *gin.Context) string {
			// Attempt to extract email from the JSON body via a peek.
			// We read the email from form/query since reading body would
			// consume it. Instead we use IP only + a tighter limit,
			// or callers can provide a custom KeyFunc.
			return c.ClientIP()
		},
		MaxAttempts:      15,
		Window:           60 * time.Second,
		LockoutThreshold: 30,
		LockoutDuration:  15 * time.Minute,
		UseContextKey:    false,
	})
}

// APIRegisterRateLimit — 3 requests/min per IP
func APIRegisterRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:register",
		MaxAttempts: 3,
		Window:      60 * time.Second,
	})
}

// APIForgotPasswordRateLimit — 3 requests/min per IP
func APIForgotPasswordRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:forgot-password",
		MaxAttempts: 3,
		Window:      60 * time.Second,
	})
}

// APIResendVerificationRateLimit — 3 requests/min per IP
func APIResendVerificationRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:resend-verification",
		MaxAttempts: 3,
		Window:      60 * time.Second,
	})
}

// APIRefreshTokenRateLimit — 10 requests/min per IP
func APIRefreshTokenRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:refresh-token",
		MaxAttempts: 10,
		Window:      60 * time.Second,
	})
}

// APIResetPasswordRateLimit — 5 requests/min per IP
func APIResetPasswordRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:reset-password",
		MaxAttempts: 5,
		Window:      60 * time.Second,
	})
}

// API2FAVerifyRateLimit — 5 requests/min per IP
func API2FAVerifyRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "api:2fa-verify",
		MaxAttempts:      5,
		Window:           60 * time.Second,
		LockoutThreshold: 10,
		LockoutDuration:  15 * time.Minute,
	})
}

// APIPasskeyLoginRateLimit — 10 requests/min per IP, lockout after 20
// (two-step ceremony means each login attempt uses 2 requests: begin + finish)
func APIPasskeyLoginRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "api:passkey-login",
		MaxAttempts:      10,
		Window:           60 * time.Second,
		LockoutThreshold: 20,
		LockoutDuration:  15 * time.Minute,
	})
}

// APIPasskey2FARateLimit — 10 requests/min per IP, lockout after 20
// (two-step ceremony: begin + finish)
func APIPasskey2FARateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "api:passkey-2fa",
		MaxAttempts:      10,
		Window:           60 * time.Second,
		LockoutThreshold: 20,
		LockoutDuration:  15 * time.Minute,
	})
}

// APIMagicLinkRateLimit — 5 requests per 15 minutes per IP
// Magic links are sensitive (email-based auth), so use a tighter window.
func APIMagicLinkRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:magic-link",
		MaxAttempts: 5,
		Window:      15 * time.Minute,
	})
}

// APISSORateLimit — 5 SSO token requests per minute per IP.
// Token issuance is JWT-protected but still rate-limited as a secondary safeguard.
func APISSORateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "api:sso-token",
		MaxAttempts: 5,
		Window:      60 * time.Second,
	})
}

// GUIMagicLinkRateLimit — 3 requests per 15 minutes per IP.
// Magic links are sensitive (email-based auth), so use a tight window.
func GUIMagicLinkRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "gui:magic-link",
		MaxAttempts: 3,
		Window:      15 * time.Minute,
	})
}

// GUIPasskeyLoginRateLimit — 10 requests/min per IP, lockout after 20
// (two-step ceremony means each login attempt uses 2 requests: begin + finish)
func GUIPasskeyLoginRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "gui:passkey-login",
		MaxAttempts:      10,
		Window:           60 * time.Second,
		LockoutThreshold: 20,
		LockoutDuration:  15 * time.Minute,
	})
}

// guiTwoFATempTokenKey rate-limits the admin GUI 2FA flow by the temporary login token
// (hashed so an arbitrary form value cannot create unbounded Redis key names), falling
// back to the client IP when no token is supplied.
func guiTwoFATempTokenKey(c *gin.Context) string {
	token := strings.TrimSpace(c.PostForm("temp_token"))
	if token == "" {
		return c.ClientIP()
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// GUIAdmin2FAVerifyRateLimit limits admin GUI 2FA verification attempts per temporary
// token. After the limit, the handler invalidates the temporary session; this stops
// TOTP guessing even when the admin password is known.
func GUIAdmin2FAVerifyRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:     "gui:2fa-verify",
		KeyFunc:       guiTwoFATempTokenKey,
		MaxAttempts:   5,
		Window:        10 * time.Minute,
		UseContextKey: true,
	})
}

// GUIAdmin2FAResendRateLimit limits resend requests per temporary token.
func GUIAdmin2FAResendRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:     "gui:2fa-resend",
		KeyFunc:       guiTwoFATempTokenKey,
		MaxAttempts:   3,
		Window:        10 * time.Minute,
		UseContextKey: true,
	})
}

// OIDCAuthorizeRateLimit — 20 requests/min per IP on the authorize endpoint.
// Protects against enumeration and brute-force on the login/consent form.
func OIDCAuthorizeRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "oidc:authorize",
		MaxAttempts:      20,
		Window:           60 * time.Second,
		LockoutThreshold: 40,
		LockoutDuration:  15 * time.Minute,
	})
}

// OIDCTokenRateLimit — 30 requests/min per IP on the token endpoint.
// Allows normal client-side refresh traffic while limiting abuse.
func OIDCTokenRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "oidc:token",
		MaxAttempts:      30,
		Window:           60 * time.Second,
		LockoutThreshold: 60,
		LockoutDuration:  5 * time.Minute,
	})
}

// OIDCUserInfoRateLimit — 60 requests/min per IP on the userinfo endpoint.
func OIDCUserInfoRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:   "oidc:userinfo",
		MaxAttempts: 60,
		Window:      60 * time.Second,
	})
}

// OIDCIntrospectRateLimit — 30 requests/min per IP on the introspect endpoint.
// Prevents token fishing via repeated introspection probes.
func OIDCIntrospectRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "oidc:introspect",
		MaxAttempts:      30,
		Window:           60 * time.Second,
		LockoutThreshold: 60,
		LockoutDuration:  5 * time.Minute,
	})
}

// OIDCRevokeRateLimit — 10 requests/min per IP on the revoke endpoint.
// Protects against mass token revocation abuse.
func OIDCRevokeRateLimit() gin.HandlerFunc {
	return RateLimitMiddleware(RateLimitConfig{
		KeyPrefix:        "oidc:revoke",
		MaxAttempts:      10,
		Window:           60 * time.Second,
		LockoutThreshold: 20,
		LockoutDuration:  15 * time.Minute,
	})
}
