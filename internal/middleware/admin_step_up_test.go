package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func stepUpTestRouter(adminID, sessionID string, settingResolver func(string) string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.GUIAdminIDKey, adminID)
		c.Set(web.GUISessionIDKey, sessionID)
		c.Set(web.GUIAdminUsernameKey, "alice")
		c.Next()
	})
	router.POST("/gui/test", AdminStepUpMiddleware(settingResolver), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	return router
}

func requireStepUpTestRedis(t *testing.T) {
	t.Helper()
	if redis.Rdb == nil {
		t.Skip("Redis is not available for step-up middleware testing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := redis.Rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis is not available for step-up middleware testing: %v", err)
	}
}

func TestAdminStepUpMiddlewareRequiresSessionMarker(t *testing.T) {
	requireStepUpTestRedis(t)
	sessionID := uuid.NewString()
	adminID := uuid.NewString()
	router := stepUpTestRouter(adminID, sessionID, nil)
	t.Cleanup(func() { _ = redis.DeleteAdminStepUp(sessionID) })

	request := func(headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/gui/test", nil)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}

	recorder := request(nil)
	if recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "/gui/step-up?return=%2Fgui%2Ftest" {
		t.Fatalf("missing marker: status=%d location=%q", recorder.Code, recorder.Header().Get("Location"))
	}

	if err := redis.SetAdminStepUp(sessionID, adminID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if recorder := request(nil); recorder.Code != http.StatusOK {
		t.Fatalf("valid marker status=%d", recorder.Code)
	}

	// A marker bound to another admin must not satisfy this request.
	if err := redis.SetAdminStepUp(sessionID, uuid.NewString(), time.Minute); err != nil {
		t.Fatal(err)
	}
	if recorder := request(nil); recorder.Code != http.StatusFound {
		t.Fatalf("other-admin marker status=%d", recorder.Code)
	}

	// The same admin in another session must not reuse the marker.
	if err := redis.SetAdminStepUp(sessionID, adminID, time.Minute); err != nil {
		t.Fatal(err)
	}
	otherSession := stepUpTestRouter(adminID, uuid.NewString(), nil)
	otherRecorder := httptest.NewRecorder()
	otherSession.ServeHTTP(otherRecorder, httptest.NewRequest(http.MethodPost, "/gui/test", nil))
	if otherRecorder.Code != http.StatusFound {
		t.Fatalf("other-session marker status=%d", otherRecorder.Code)
	}

	// An expired (or otherwise absent) marker forces re-authentication again.
	if err := redis.SetAdminStepUp(sessionID, adminID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := redis.DeleteAdminStepUp(sessionID); err != nil {
		t.Fatal(err)
	}
	if recorder := request(nil); recorder.Code != http.StatusFound {
		t.Fatalf("expired marker status=%d", recorder.Code)
	}

	// HTMX requests receive HX-Redirect instead of a full-page 302.
	if err := redis.DeleteAdminStepUp(sessionID); err != nil {
		t.Fatal(err)
	}
	recorder = request(map[string]string{"HX-Request": "true"})
	if recorder.Code != http.StatusForbidden || recorder.Header().Get("HX-Redirect") != "/gui/step-up?return=%2Fgui%2Ftest" {
		t.Fatalf("HTMX missing marker: status=%d hx-redirect=%q", recorder.Code, recorder.Header().Get("HX-Redirect"))
	}

	// The admin returns to the page that sent the HTMX request, never to another site.
	for current, want := range map[string]string{
		"https://auth.example.com/gui/scim?tab=targets": "/gui/step-up?return=%2Fgui%2Fscim%3Ftab%3Dtargets",
		"https://evil.example.net//evil.example.net/x":  "/gui/step-up?return=%2Fgui%2F",
		"javascript:alert(1)":                           "/gui/step-up?return=%2Fgui%2Ftest",
	} {
		recorder = request(map[string]string{"HX-Request": "true", "HX-Current-URL": current})
		if got := recorder.Header().Get("HX-Redirect"); got != want {
			t.Fatalf("HX-Current-URL %q: hx-redirect=%q, want %q", current, got, want)
		}
	}

	// Rollback switch bypasses enforcement.
	disabled := stepUpTestRouter(adminID, sessionID, func(key string) string {
		if key == "ADMIN_STEP_UP_ENABLED" {
			return "false"
		}
		return ""
	})
	disabledRecorder := httptest.NewRecorder()
	disabled.ServeHTTP(disabledRecorder, httptest.NewRequest(http.MethodPost, "/gui/test", nil))
	if disabledRecorder.Code != http.StatusOK {
		t.Fatalf("disabled enforcement status=%d", disabledRecorder.Code)
	}
}

func TestAdminStepUpMiddlewareFailsClosedWithoutRedis(t *testing.T) {
	previous := redis.Rdb
	redis.Rdb = nil
	t.Cleanup(func() { redis.Rdb = previous })

	router := stepUpTestRouter(uuid.NewString(), uuid.NewString(), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/gui/test", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want=%d body=%s", recorder.Code, http.StatusServiceUnavailable, recorder.Body.String())
	}
	if recorder.Header().Get("Retry-After") != "5" {
		t.Fatalf("Retry-After=%q", recorder.Header().Get("Retry-After"))
	}
}

func TestSafeStepUpReturnPath(t *testing.T) {
	cases := map[string]string{
		"":                          "/gui/",
		"/gui":                      "/gui/",
		"/gui/admins?page=2":        "/gui/admins?page=2",
		"/gui/step-up":              "/gui/",
		"/gui/login":                "/gui/",
		"https://evil.example/gui":  "/gui/",
		"//evil.example/gui":        "/gui/",
		"/other":                    "/gui/",
		"/gui/x%0d%0aSet-Cookie: x": "/gui/",
		"/gui/ok\r\nLocation: x":    "/gui/",
	}
	for raw, want := range cases {
		if got := safeStepUpReturnPath(raw); got != want {
			t.Fatalf("safeStepUpReturnPath(%q)=%q want=%q", raw, got, want)
		}
	}
}
