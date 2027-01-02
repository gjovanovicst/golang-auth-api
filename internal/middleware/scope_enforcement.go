package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/web"
)

// adminScopeTop maps the first literal segment after /admin to its scope resource.
var adminScopeTop = map[string]string{
	"activity-logs":      "logs",
	"oidc":               "oidc",
	"organizations":      "organizations",
	"teams":              "teams",
	"scim-tokens":        "scim",
	"scim-targets":       "scim",
	"tenants":            "tenants",
	"apps":               "apps",
	"email-config":       "email",
	"email-servers":      "email",
	"email-test":         "email",
	"email-types":        "email",
	"email-variables":    "email",
	"email-templates":    "email",
	"email-suppressions": "email",
	"send-email":         "email",
	"oauth-config":       "oauth",
	"rbac":               "rbac",
	"webhooks":           "webhooks",
	"users":              "users",
	"ip-rules":           "ip-rules",
}

// adminAppSubScopes gives the app-scoped admin sub-routes their own least-privilege
// resources instead of the broad apps:* scope.
var adminAppSubScopes = map[string]string{
	"email-config":  "email",
	"email-test":    "email",
	"email-servers": "email",
	"send-email":    "email",
	"oauth-config":  "oauth",
	"ip-rules":      "ip-rules",
}

// appScopeSegments maps /app/:id/* route segments to scope resources.
var appScopeSegments = map[string]string{
	"email-config":  "email",
	"email-servers": "email",
	"email-test":    "email",
	"send-email":    "email",
	"webhooks":      "webhooks",
}

// scopeRouteResource derives the resource name from a matched Gin route template.
// Params are skipped; an app-scoped admin sub-route such as /admin/apps/:id/ip-rules
// uses its specific resource instead of the parent apps resource.
func scopeRouteResource(fullPath, prefix string) (string, bool) {
	rest := strings.TrimPrefix(fullPath, prefix)
	if rest == fullPath || rest == "" {
		return "", false
	}
	var segments []string
	for _, segment := range strings.Split(strings.Trim(rest, "/"), "/") {
		if segment != "" && !strings.HasPrefix(segment, ":") && !strings.HasPrefix(segment, "*") {
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return "", false
	}
	if prefix == "/admin/" {
		top := segments[0]
		if top == "apps" {
			for _, segment := range segments[1:] {
				if resource, ok := adminAppSubScopes[segment]; ok {
					return resource, true
				}
			}
			return "apps", true
		}
		if resource, ok := adminScopeTop[top]; ok {
			return resource, true
		}
		return "", false
	}
	if prefix == "/app/" {
		for _, segment := range segments {
			if resource, ok := appScopeSegments[segment]; ok {
				return resource, true
			}
		}
		return "", false
	}
	return "", false
}

func scopeAction(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return "read"
	default:
		return "write"
	}
}

func requireResourceScope(prefix, broadResource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		// The static ADMIN_API_KEY env-var path is intentionally unrestricted and
		// has no scopes value in the context. DB-backed admin/app keys always set
		// ApiKeyScopesKey (including an empty slice).
		if _, hasScopes := c.Get(web.ApiKeyScopesKey); !hasScopes {
			c.Next()
			return
		}
		// Explicit unrestricted / area-wide scopes do not depend on route mapping.
		if HasScope(c, "*") || HasScope(c, broadResource+":*") {
			c.Next()
			return
		}
		resource, ok := scopeRouteResource(c.FullPath(), prefix)
		if !ok {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "API key scope is not configured for this route"})
			return
		}
		action := scopeAction(c.Request.Method)
		required := resource + ":" + action
		if !HasScope(c, required) && !HasScope(c, broadResource+":"+action) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error":          "API key is missing the required scope",
				"required_scope": required,
			})
			return
		}
		c.Next()
	}
}

// AdminScopeMiddleware enforces resource scopes on /admin/* routes for DB-backed admin
// keys. The static ADMIN_API_KEY remains unrestricted. Empty scopes deny by default;
// `scope:*`, `resource:*` and the broad `admin:read`/`admin:write` scopes are supported.
func AdminScopeMiddleware() gin.HandlerFunc {
	return requireResourceScope("/admin/", "admin")
}

// AppScopeMiddleware enforces resource scopes on /app/:id/* routes for app keys.
// An empty scope list denies by default; `app:read`/`app:write` are the broad scopes.
func AppScopeMiddleware() gin.HandlerFunc {
	return requireResourceScope("/app/", "app")
}

// AdminMetricsScopeMiddleware protects the admin-only /metrics endpoint, which is
// registered outside the /admin group. Admin keys need metrics:read, admin:read (or
// admin:*), or *; the static env key remains unrestricted.
func AdminMetricsScopeMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, hasScopes := c.Get(web.ApiKeyScopesKey); !hasScopes {
			c.Next()
			return
		}
		if !HasScope(c, "metrics:read") && !HasScope(c, "admin:read") && !HasScope(c, "*") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error":          "API key is missing the required scope",
				"required_scope": "metrics:read",
			})
			return
		}
		c.Next()
	}
}
