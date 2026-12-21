package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestRateLimitClass(t *testing.T) {
	cases := map[string]string{
		"api:login":           "login",
		"api:register":        "register",
		"api:2fa-verify":      "2fa",
		"api:passkey-2fa":     "2fa",
		"api:refresh-token":   "api",
		"api:forgot-password": "api",
		"api:magic-link":      "api",
		"gui:login":           "",
		"oidc:token":          "",
	}
	for prefix, want := range cases {
		if got := RateLimitClass(prefix); got != want {
			t.Fatalf("prefix %q: got %q, want %q", prefix, got, want)
		}
	}
}

func newTestContextWithApp(appID uuid.UUID) *gin.Context {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	c.Set(AppIDKey, appID)
	return c
}

func TestEffectiveRateLimitConfigAppliesOverride(t *testing.T) {
	appID := uuid.New()
	previous := rateLimitOverride
	t.Cleanup(func() { rateLimitOverride = previous })

	SetRateLimitOverrides(func(gotApp uuid.UUID, class string) int {
		if gotApp != appID || class != "login" {
			t.Fatalf("resolver called with app=%s class=%q", gotApp, class)
		}
		return 60
	})

	cfg := RateLimitConfig{KeyPrefix: "api:login", MaxAttempts: 15, Window: 30 * time.Second}
	effective := effectiveRateLimitConfig(newTestContextWithApp(appID), cfg)

	if effective.MaxAttempts != 60 {
		t.Fatalf("MaxAttempts: got %d, want 60", effective.MaxAttempts)
	}
	if effective.Window != time.Minute {
		t.Fatalf("Window: got %v, want 1m", effective.Window)
	}
}

func TestEffectiveRateLimitConfigKeepsDefaultWithoutOverride(t *testing.T) {
	appID := uuid.New()
	previous := rateLimitOverride
	t.Cleanup(func() { rateLimitOverride = previous })

	SetRateLimitOverrides(func(uuid.UUID, string) int { return 0 })

	cfg := RateLimitConfig{KeyPrefix: "api:login", MaxAttempts: 15, Window: 30 * time.Second}
	effective := effectiveRateLimitConfig(newTestContextWithApp(appID), cfg)

	if effective.MaxAttempts != 15 || effective.Window != 30*time.Second {
		t.Fatalf("defaults must be preserved, got %+v", effective)
	}
}

func TestEffectiveRateLimitConfigIgnoresGUILimiter(t *testing.T) {
	appID := uuid.New()
	previous := rateLimitOverride
	t.Cleanup(func() { rateLimitOverride = previous })

	called := false
	SetRateLimitOverrides(func(uuid.UUID, string) int {
		called = true
		return 999
	})

	cfg := RateLimitConfig{KeyPrefix: "gui:login", MaxAttempts: 5, Window: time.Minute}
	effective := effectiveRateLimitConfig(newTestContextWithApp(appID), cfg)

	if called {
		t.Fatal("GUI limiter must not resolve a per-app override")
	}
	if effective.MaxAttempts != 5 {
		t.Fatalf("GUI limiter must stay at 5, got %d", effective.MaxAttempts)
	}
}
