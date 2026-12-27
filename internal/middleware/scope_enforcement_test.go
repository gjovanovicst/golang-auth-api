package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestScopeRouteResource(t *testing.T) {
	cases := []struct {
		path   string
		prefix string
		want   string
		ok     bool
	}{
		{"/admin/users/export", "/admin/", "users", true},
		{"/admin/tenants", "/admin/", "tenants", true},
		{"/admin/apps/:id", "/admin/", "apps", true},
		{"/admin/apps/:id/ip-rules", "/admin/", "ip-rules", true},
		{"/admin/apps/:id/email-config", "/admin/", "email", true},
		{"/admin/apps/:id/oauth-config", "/admin/", "oauth", true},
		{"/admin/email-templates/preview", "/admin/", "email", true},
		{"/admin/webhooks/apps/:app_id", "/admin/", "webhooks", true},
		{"/admin/rbac/user-roles", "/admin/", "rbac", true},
		{"/admin/activity-logs/export", "/admin/", "logs", true},
		{"/admin/scim-tokens", "/admin/", "scim", true},
		{"/admin/organizations/:id/admins", "/admin/", "organizations", true},
		{"/admin/unknown-resource", "/admin/", "", false},
		{"/app/:id/email-config", "/app/", "email", true},
		{"/app/:id/webhooks/:webhook_id/toggle", "/app/", "webhooks", true},
		{"/app/:id/unknown", "/app/", "", false},
	}
	for _, tc := range cases {
		got, ok := scopeRouteResource(tc.path, tc.prefix)
		if got != tc.want || ok != tc.ok {
			t.Errorf("scopeRouteResource(%q, %q) = (%q, %v), want (%q, %v)", tc.path, tc.prefix, got, ok, tc.want, tc.ok)
		}
	}
}

func scopeTestRouter(routePrefix, method, route string, scopes []string, scopesSet bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if scopesSet {
			c.Set(web.ApiKeyScopesKey, scopes)
		}
		c.Next()
	})
	if routePrefix == "/admin/" {
		router.Use(AdminScopeMiddleware())
	} else {
		router.Use(AppScopeMiddleware())
	}
	router.Handle(method, route, func(c *gin.Context) { c.Status(http.StatusOK) })
	return router
}

func scopeRequest(t *testing.T, router *gin.Engine, method, path string) int {
	t.Helper()
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder.Code
}

func TestAdminScopeMiddleware(t *testing.T) {
	orgID := uuid.New().String()
	cases := []struct {
		name      string
		scopes    []string
		scopesSet bool
		method    string
		route     string
		path      string
		want      int
	}{
		{"static key without scopes is unrestricted", nil, false, http.MethodPost, "/admin/tenants", "/admin/tenants", http.StatusOK},
		{"empty scopes deny by default", []string{}, true, http.MethodPost, "/admin/tenants", "/admin/tenants", http.StatusForbidden},
		{"users:read cannot create tenant", []string{"users:read"}, true, http.MethodPost, "/admin/tenants", "/admin/tenants", http.StatusForbidden},
		{"users:read can export users", []string{"users:read"}, true, http.MethodGet, "/admin/users/export", "/admin/users/export", http.StatusOK},
		{"correct write scope allowed", []string{"tenants:write"}, true, http.MethodPost, "/admin/tenants", "/admin/tenants", http.StatusOK},
		{"resource read wildcard allowed", []string{"users:*"}, true, http.MethodGet, "/admin/users/export", "/admin/users/export", http.StatusOK},
		{"broad admin read allowed for read", []string{"admin:read"}, true, http.MethodGet, "/admin/users/export", "/admin/users/export", http.StatusOK},
		{"broad admin read denied for write", []string{"admin:read"}, true, http.MethodPost, "/admin/tenants", "/admin/tenants", http.StatusForbidden},
		{"organizations read cannot add admin", []string{"organizations:read"}, true, http.MethodPost, "/admin/organizations/:id/admins", "/admin/organizations/" + orgID + "/admins", http.StatusForbidden},
		{"organizations write can add admin", []string{"organizations:write"}, true, http.MethodPost, "/admin/organizations/:id/admins", "/admin/organizations/" + orgID + "/admins", http.StatusOK},
		{"global wildcard allowed", []string{"*"}, true, http.MethodPost, "/admin/unknown", "/admin/unknown", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := scopeTestRouter("/admin/", tc.method, tc.route, tc.scopes, tc.scopesSet)
			if got := scopeRequest(t, router, tc.method, tc.path); got != tc.want {
				t.Fatalf("status=%d want=%d", got, tc.want)
			}
		})
	}
}

func TestAppScopeMiddleware(t *testing.T) {
	cases := []struct {
		name   string
		scopes []string
		method string
		route  string
		path   string
		want   int
	}{
		{"empty scopes denied", []string{}, http.MethodGet, "/app/:id/email-config", "/app/a/email-config", http.StatusForbidden},
		{"email read allowed", []string{"email:read"}, http.MethodGet, "/app/:id/email-config", "/app/a/email-config", http.StatusOK},
		{"webhooks write not enough for email", []string{"webhooks:write"}, http.MethodGet, "/app/:id/email-config", "/app/a/email-config", http.StatusForbidden},
		{"app read broad allowed", []string{"app:read"}, http.MethodGet, "/app/:id/webhooks", "/app/a/webhooks", http.StatusOK},
		{"app write denied for read", []string{"app:write"}, http.MethodGet, "/app/:id/webhooks", "/app/a/webhooks", http.StatusForbidden},
		{"webhooks write allowed", []string{"webhooks:write"}, http.MethodPost, "/app/:id/webhooks", "/app/a/webhooks", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := scopeTestRouter("/app/", tc.method, tc.route, tc.scopes, true)
			if got := scopeRequest(t, router, tc.method, tc.path); got != tc.want {
				t.Fatalf("status=%d want=%d", got, tc.want)
			}
		})
	}
}

// TestEveryAdminAndAppRouteHasScopeResource fails if a new /admin or /app route is added
// without a scope resource mapping. This guards against the class of bug where a scope
// control exists but no route invokes it.
func TestAdminMetricsScopeMiddleware(t *testing.T) {
	cases := []struct {
		name      string
		scopes    []string
		scopesSet bool
		want      int
	}{
		{"static key unrestricted", nil, false, http.StatusOK},
		{"empty scopes denied", []string{}, true, http.StatusForbidden},
		{"metrics read allowed", []string{"metrics:read"}, true, http.StatusOK},
		{"admin read allowed", []string{"admin:read"}, true, http.StatusOK},
		{"admin wildcard allowed", []string{"admin:*"}, true, http.StatusOK},
		{"global wildcard allowed", []string{"*"}, true, http.StatusOK},
		{"users read denied", []string{"users:read"}, true, http.StatusForbidden},
		{"admin write denied for metrics", []string{"admin:write"}, true, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				if tc.scopesSet {
					c.Set(web.ApiKeyScopesKey, tc.scopes)
				}
				c.Next()
			})
			router.GET("/metrics", AdminMetricsScopeMiddleware(), func(c *gin.Context) { c.Status(http.StatusOK) })
			if got := scopeRequest(t, router, http.MethodGet, "/metrics"); got != tc.want {
				t.Fatalf("status=%d want=%d", got, tc.want)
			}
		})
	}
}

func TestEveryAdminAndAppRouteHasScopeResource(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	source, err := os.ReadFile(filepath.Join(root, "cmd", "api", "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	pattern := regexp.MustCompile(`(?m)^\s*(adminRoutes|appRoutes|adminOIDC|adminOIDCKey)\.(GET|POST|PUT|DELETE|PATCH)\("([^"]+)"`)
	matches := pattern.FindAllStringSubmatch(string(source), -1)
	if len(matches) == 0 {
		t.Fatal("route inventory test found no admin/app routes; regex may be stale")
	}
	// /metrics is registered outside the /admin group but is admin-key protected.
	metricsRoute := regexp.MustCompile(`metricsGroup\.GET\("/metrics"`)
	metricsScope := regexp.MustCompile(`metricsGroup\.Use\(middleware\.AdminMetricsScopeMiddleware\(\)\)`)
	if !metricsRoute.MatchString(string(source)) || !metricsScope.MatchString(string(source)) {
		t.Error("/metrics must be registered and use AdminMetricsScopeMiddleware")
	}
	for _, match := range matches {
		group, route := match[1], match[3]
		prefix, fullPath := "/admin/", "/admin"+route
		switch group {
		case "appRoutes":
			prefix, fullPath = "/app/", "/app/:id"+route
		case "adminOIDC":
			fullPath = "/admin/oidc/apps/:id/clients" + route
		case "adminOIDCKey":
			fullPath = "/admin/oidc/apps/:id/signing-key" + route
		}
		if _, mapped := scopeRouteResource(fullPath, prefix); !mapped {
			t.Errorf("route %s %s has no API-key scope resource mapping", group, route)
		}
	}
}

// TestEveryAdminAuthGroupHasScopeMiddleware guards the wiring itself: every route group
// authenticated with the admin API key must also apply a scope middleware, so adding a
// new admin-key group cannot silently skip the scope check.
func TestEveryAdminAuthGroupHasScopeMiddleware(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	raw, err := os.ReadFile(filepath.Join(root, "cmd", "api", "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	source := string(raw)
	authPattern := regexp.MustCompile(`(?m)^\s*(\w+)\.Use\(middleware\.AdminAuthMiddleware\(`)
	groups := authPattern.FindAllStringSubmatch(source, -1)
	if len(groups) == 0 {
		t.Fatal("no admin-key route groups found; regex may be stale")
	}
	for _, match := range groups {
		group := match[1]
		hasResourceScope := regexp.MustCompile(regexp.QuoteMeta(group) + `\.Use\(middleware\.AdminScopeMiddleware\(\)\)`).MatchString(source)
		hasMetricsScope := regexp.MustCompile(regexp.QuoteMeta(group) + `\.Use\(middleware\.AdminMetricsScopeMiddleware\(\)\)`).MatchString(source)
		if !hasResourceScope && !hasMetricsScope {
			t.Errorf("admin route group %q uses AdminAuthMiddleware without a scope middleware", group)
		}
	}
	appPattern := regexp.MustCompile(`(?m)^\s*(\w+)\.Use\(middleware\.AppApiKeyMiddleware\(`)
	appGroups := appPattern.FindAllStringSubmatch(source, -1)
	if len(appGroups) == 0 {
		t.Fatal("no app-key route groups found; regex may be stale")
	}
	for _, match := range appGroups {
		group := match[1]
		if !regexp.MustCompile(regexp.QuoteMeta(group) + `\.Use\(middleware\.AppScopeMiddleware\(\)\)`).MatchString(source) {
			t.Errorf("app route group %q uses AppApiKeyMiddleware without AppScopeMiddleware", group)
		}
	}
}
