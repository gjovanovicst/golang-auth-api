package middleware

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/audit"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// AdminStepUpMiddleware enforces the recent local re-authentication marker for sensitive
// admin GUI mutations. The marker is tied to the current admin session and admin ID in
// Redis. API-key routes are not wrapped by this middleware and keep their own scope model.
func AdminStepUpMiddleware(settingResolver func(string) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !adminStepUpEnabled(settingResolver) {
			c.Next()
			return
		}
		sessionID := c.GetString(web.GUISessionIDKey)
		adminID := c.GetString(web.GUIAdminIDKey)
		if sessionID == "" || adminID == "" {
			c.Set(web.AdminStepUpFailureKey, true)
			audit.AdminAction(c, "admin_step_up.required", uuid.Nil, c.Request.URL.Path, map[string]interface{}{
				"reason": "missing_session",
				"method": c.Request.Method,
			})
			redirectToStepUp(c)
			return
		}
		marker, err := redis.GetAdminStepUp(sessionID)
		if err != nil {
			c.Set(web.AdminStepUpFailureKey, true)
			audit.AdminAction(c, "admin_step_up.unavailable", uuid.Nil, c.Request.URL.Path, map[string]interface{}{
				"reason": "redis_unavailable",
				"method": c.Request.Method,
			})
			c.Header("Retry-After", redis.StateRetryAfterSeconds)
			c.String(http.StatusServiceUnavailable, "Re-authentication is temporarily unavailable. Please try again.")
			c.Abort()
			return
		}
		if marker == "" || marker != adminID {
			c.Set(web.AdminStepUpFailureKey, true)
			audit.AdminAction(c, "admin_step_up.required", uuid.Nil, c.Request.URL.Path, map[string]interface{}{
				"reason": "missing_or_expired",
				"method": c.Request.Method,
			})
			redirectToStepUp(c)
			return
		}
		c.Next()
	}
}

func adminStepUpEnabled(settingResolver func(string) string) bool {
	if settingResolver == nil {
		return true
	}
	raw := strings.TrimSpace(settingResolver("ADMIN_STEP_UP_ENABLED"))
	if raw == "" {
		return true
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		// Security-sensitive settings fail safe to enforcement.
		return true
	}
	return enabled
}

func redirectToStepUp(c *gin.Context) {
	htmx := strings.EqualFold(c.GetHeader("HX-Request"), "true")
	returnTo := c.Request.URL.RequestURI()
	if htmx {
		// The request URL is a page fragment or a mutation, so return to the page that sent it.
		// Only its path and query are used.
		if page, err := url.Parse(c.GetHeader("HX-Current-URL")); err == nil && page.Path != "" {
			returnTo = page.RequestURI()
		}
	}
	target := "/gui/step-up?return=" + url.QueryEscape(safeStepUpReturnPath(returnTo))
	if htmx {
		c.Header("HX-Redirect", target)
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Redirect(http.StatusFound, target)
	c.Abort()
}

func safeStepUpReturnPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/gui" {
		return "/gui/"
	}
	if !strings.HasPrefix(raw, "/gui/") || strings.HasPrefix(raw, "/gui/step-up") ||
		strings.HasPrefix(raw, "/gui/login") || strings.HasPrefix(raw, "/gui/logout") {
		return "/gui/"
	}
	lower := strings.ToLower(raw)
	if strings.ContainsAny(raw, "\r\n") || strings.Contains(lower, "%0d") || strings.Contains(lower, "%0a") {
		return "/gui/"
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Scheme != "" {
		return "/gui/"
	}
	return raw
}
