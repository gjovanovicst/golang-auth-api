package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestSafeAdminRedirect(t *testing.T) {
	cases := map[string]string{
		"":                                "/gui/",
		"/gui":                            "/gui/",
		"/gui/":                           "/gui/",
		"/gui/applications?x=1":           "/gui/applications?x=1",
		"/gui/my-account?sso_link=linked": "/gui/my-account?sso_link=linked",
		"/gui/login?redirect=/x":          "/gui/",
		"https://evil.example/gui/x":      "/gui/",
		"//evil.example/gui/x":            "/gui/",
		"/other":                          "/gui/",
		"/gui/%0d%0aLocation:%20evil":     "/gui/",
		"/gui/ok\r\nSet-Cookie: evil=1":   "/gui/",
	}
	for raw, want := range cases {
		if got := safeAdminRedirect(raw); got != want {
			t.Fatalf("safeAdminRedirect(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestAdminCanUseProviderSuperAdmin(t *testing.T) {
	handler := &GUIHandler{}
	provider := &models.OrganizationSSOProvider{OrganizationID: uuid.New()}
	if !handler.adminCanUseProvider(&models.AdminAccount{IsSuperAdmin: true}, provider) {
		t.Fatal("super-admin access to provider was denied")
	}
	if handler.adminCanUseProvider(nil, provider) {
		t.Fatal("nil admin was allowed to use a provider")
	}
}

func TestAdminSSOLoginPageRenders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{AdminSSOLogin: &orgsso.AdminLoginService{}}
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/sso/login", handler.AdminSSOLoginPage)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/sso/login?redirect=/gui/applications", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, want := range []string{
		"Organization SSO",
		`action="/gui/sso/login"`,
		`name="email"`,
		`name="redirect" value="/gui/applications"`,
		`/gui/login?redirect=%2Fgui%2Fapplications`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin SSO login page is missing %q", want)
		}
	}
}

func TestLoginPageShowsOrganizationSSO(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{}
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/login", handler.LoginPage)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/login?redirect=/gui/applications", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{"Sign in with Organization SSO", "/gui/sso/login?redirect=%2Fgui%2Fapplications"} {
		if !strings.Contains(body, want) {
			t.Fatalf("login page is missing %q", want)
		}
	}
}

func TestAdminSSOLoginRateLimited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{AdminSSOLogin: &orgsso.AdminLoginService{}}
	router := gin.New()
	router.HTMLRender = renderer
	router.POST("/gui/sso/login", func(c *gin.Context) {
		c.Set(web.RateLimitErrorKey, "slow down")
		handler.AdminSSOLoginDiscover(c)
	})
	router.POST("/gui/sso/login/:provider_id", func(c *gin.Context) {
		c.Set(web.RateLimitErrorKey, "slow down")
		handler.AdminSSOLoginStart(c)
	})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/gui/sso/login", strings.NewReader("email=alice@example.com"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusTooManyRequests || !strings.Contains(recorder.Body.String(), "Too many sign-in attempts") {
		t.Fatalf("discovery rate limit: status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/gui/sso/login/"+uuid.NewString(), nil)
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusTooManyRequests || !strings.Contains(recorder.Body.String(), "Too many sign-in attempts") {
		t.Fatalf("start rate limit: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
