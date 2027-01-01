package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPageError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.HTMLRender = renderer
	handler := func(c *gin.Context) {
		c.Set(GUIAdminUsernameKey, "alice")
		c.Set(CSRFTokenKey, "csrf-value")
		PageError(c, http.StatusServiceUnavailable, "<b>off</b>")
	}
	router.GET("/gui/oidc-clients", handler)
	router.POST("/gui/oidc-clients", handler)

	for _, tc := range []struct {
		name, method, target string
		htmx, wantPage       bool
	}{
		{"direct load", http.MethodGet, "", false, true},
		{"menu click", http.MethodGet, "page-content", true, true},
		{"fragment", http.MethodGet, "client-list", true, false},
		{"form post", http.MethodPost, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/gui/oidc-clients", nil)
			if tc.htmx {
				req.Header.Set("HX-Request", "true")
				req.Header.Set("HX-Target", tc.target)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			body := rec.Body.String()
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d", rec.Code)
			}
			if !strings.Contains(body, "&lt;b&gt;off&lt;/b&gt;") || strings.Contains(body, "<b>off</b>") {
				t.Fatal("message is missing or not escaped")
			}
			isPage := strings.Contains(body, `id="page-content" data-active-page="oidc-clients"`) &&
				strings.Contains(body, `id="sidebar-nav"`) && strings.Contains(body, "csrf-value")
			if isPage != tc.wantPage {
				t.Fatalf("page = %v, want %v", isPage, tc.wantPage)
			}
		})
	}
}
