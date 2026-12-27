package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAppIDMiddlewareSkipsEnterpriseSSO(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AppIDMiddleware())
	router.GET("/auth/sso/oidc/callback", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/auth/sso/:app_id/providers", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/protected", func(c *gin.Context) { c.Status(http.StatusOK) })

	for _, path := range []string{"/auth/sso/oidc/callback", "/auth/sso/123/providers"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s without X-App-ID: status=%d, want 200", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/protected", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("non-SSO route without X-App-ID: status=%d, want 400", rec.Code)
	}
}
