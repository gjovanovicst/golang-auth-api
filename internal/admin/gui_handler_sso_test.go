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
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{SSOService: &orgsso.Service{}}
	router := gin.New()
	router.HTMLRender = renderer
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
	if !strings.Contains(recorder.Body.String(), `id="sidebar-nav"`) {
		t.Fatal("the refusal page has no menu")
	}
}

func TestOIDCClientsPageExplainsDisabledProvider(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/oidc-clients", (&GUIHandler{}).OIDCClientsPage)
	request := httptest.NewRequest(http.MethodGet, "/gui/oidc-clients", nil)
	request.Header.Set("HX-Request", "true")
	request.Header.Set("HX-Target", "page-content")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	body := recorder.Body.String()
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(body, "OIDC_ENABLED=true") ||
		!strings.Contains(body, `id="page-content"`) {
		t.Fatalf("status=%d, body does not explain the disabled provider", recorder.Code)
	}
}

func TestSSOProviderNameConflictAPIAndGUIErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writeSSOError(c, orgsso.ErrProviderNameTaken, "Failed to create SSO provider")
	if recorder.Code != http.StatusConflict {
		t.Fatalf("writeSSOError(ErrProviderNameTaken) status=%d, want 409", recorder.Code)
	}
	apiBody := recorder.Body.String()
	if !strings.Contains(apiBody, orgsso.ErrProviderNameTaken.Error()) {
		t.Fatalf("API response %q does not contain expected message %q", apiBody, orgsso.ErrProviderNameTaken.Error())
	}
	if strings.Contains(strings.ToLower(apiBody), "sql") || strings.Contains(strings.ToLower(apiBody), "constraint") {
		t.Fatalf("API response leaked database details: %q", apiBody)
	}

	guiMsg := ssoGUIError(orgsso.ErrProviderNameTaken, "Failed to create OIDC provider.")
	if guiMsg != orgsso.ErrProviderNameTaken.Error() {
		t.Fatalf("ssoGUIError(ErrProviderNameTaken) = %q, want %q", guiMsg, orgsso.ErrProviderNameTaken.Error())
	}
}
