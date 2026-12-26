package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/web"
)

func twoFATestRouter(mw gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/test", mw, func(c *gin.Context) {
		if msg, exists := c.Get(web.RateLimitErrorKey); exists {
			c.String(http.StatusTooManyRequests, "%v", msg)
			return
		}
		c.Status(http.StatusOK)
	})
	return router
}

func twoFATestRequest(router *gin.Engine, token string) int {
	request := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("temp_token="+token+"&code=000000"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder.Code
}

func TestGUIAdmin2FAVerifyRateLimitPerTempToken(t *testing.T) {
	clearRateLimitState("gui:2fa-verify")
	router := twoFATestRouter(GUIAdmin2FAVerifyRateLimit())
	for i := 0; i < 5; i++ {
		if status := twoFATestRequest(router, "token-a"); status != http.StatusOK {
			t.Fatalf("attempt %d: status=%d want=200", i+1, status)
		}
	}
	if status := twoFATestRequest(router, "token-a"); status != http.StatusTooManyRequests {
		t.Fatalf("6th attempt should be rate limited, got %d", status)
	}
	if status := twoFATestRequest(router, "token-b"); status != http.StatusOK {
		t.Fatalf("a different temp token must have its own budget, got %d", status)
	}
	clearRateLimitState("gui:2fa-verify")
}

func TestGUIAdmin2FAResendRateLimitPerTempToken(t *testing.T) {
	clearRateLimitState("gui:2fa-resend")
	router := twoFATestRouter(GUIAdmin2FAResendRateLimit())
	for i := 0; i < 3; i++ {
		if status := twoFATestRequest(router, "resend-token"); status != http.StatusOK {
			t.Fatalf("resend %d: status=%d want=200", i+1, status)
		}
	}
	if status := twoFATestRequest(router, "resend-token"); status != http.StatusTooManyRequests {
		t.Fatalf("4th resend should be rate limited, got %d", status)
	}
	clearRateLimitState("gui:2fa-resend")
}
