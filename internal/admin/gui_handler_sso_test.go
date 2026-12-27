package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestEnterpriseSSOPageRendersForOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{SSOService: &orgsso.Service{}}
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/enterprise-sso", func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, uuid.New())
		c.Set(web.ActiveOrganizationNameKey, "Acme")
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIOrgRoleKey, "owner")
		c.Set(web.GUIAdminUsernameKey, "owner")
		c.Set(web.CSRFTokenKey, "csrf-token")
		handler.EnterpriseSSOPage(c)
	})
	request := httptest.NewRequest(http.MethodGet, "/gui/enterprise-sso", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{"Enterprise SSO", "Acme", "/gui/sso/domains", "/gui/sso/providers", "/gui/sso/policy"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
}

func TestEnterpriseSSOPageForbidsOrgAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &GUIHandler{SSOService: &orgsso.Service{}}
	router := gin.New()
	router.GET("/gui/enterprise-sso", func(c *gin.Context) {
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIOrgRoleKey, "admin")
		handler.EnterpriseSSOPage(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/enterprise-sso", nil))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403", recorder.Code)
	}
}
