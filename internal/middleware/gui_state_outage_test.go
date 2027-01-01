package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type failingSessionValidator struct {
	web.SessionValidator
	err error
}

func (v failingSessionValidator) ValidateSession(string) (*models.AdminAccount, error) {
	return nil, v.err
}

func TestGUIAuthKeepsSessionCookieDuringOutage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	request := func(validationErr error) *httptest.ResponseRecorder {
		router := gin.New()
		router.Use(GUIAuthMiddleware(failingSessionValidator{err: validationErr}))
		router.POST("/gui/test", func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodPost, "/gui/test", nil)
		req.AddCookie(&http.Cookie{Name: web.AdminSessionCookie, Value: "session"})
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}

	outage := request(fmt.Errorf("session store: %w", redis.ErrStateUnavailable))
	if outage.Code != http.StatusServiceUnavailable || outage.Header().Get("Retry-After") == "" {
		t.Fatalf("outage: status=%d retry-after=%q", outage.Code, outage.Header().Get("Retry-After"))
	}
	if cookie := outage.Header().Get("Set-Cookie"); cookie != "" {
		t.Fatalf("outage cleared the session cookie: %q", cookie)
	}

	invalid := request(errors.New("invalid or expired session"))
	if invalid.Code != http.StatusFound || invalid.Header().Get("Set-Cookie") == "" {
		t.Fatalf("invalid session: status=%d set-cookie=%q", invalid.Code, invalid.Header().Get("Set-Cookie"))
	}
}

// Redis is lost after the admin stepped up but before the sensitive mutation.
func TestAdminStepUpOutageBetweenMarkerAndMutation(t *testing.T) {
	redistest.Connect(t)
	sessionID, adminID := uuid.NewString(), uuid.NewString()
	if err := redis.SetAdminStepUp(sessionID, adminID, time.Minute); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = redis.DeleteAdminStepUp(sessionID) })
	mutate := func() *httptest.ResponseRecorder {
		// A new router per request: the marker must not depend on the instance.
		recorder := httptest.NewRecorder()
		stepUpTestRouter(adminID, sessionID, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/gui/test", nil))
		return recorder
	}

	recoverRedis := redistest.Break(t)
	if recorder := mutate(); recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("outage: status=%d retry-after=%q", recorder.Code, recorder.Header().Get("Retry-After"))
	}
	recoverRedis()
	if recorder := mutate(); recorder.Code != http.StatusOK {
		t.Fatalf("after recovery: status=%d", recorder.Code)
	}
}
