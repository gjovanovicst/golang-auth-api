package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	AppIDKey     = "app_id"
	DefaultAppID = "00000000-0000-0000-0000-000000000001"
	HeaderAppID  = "X-App-ID"
)

func AppIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path

		// Skip validation for Swagger documentation, Admin API routes, GUI routes,
		// OIDC routes (OIDC routes carry app_id in URL path, not X-App-ID header), and
		// provider webhook receivers (they authenticate with the provider's signature and
		// carry the application in the URL path). Liveness/readiness must not require an
		// application context.
		if (len(path) >= 8 && path[:8] == "/swagger") ||
			(len(path) >= 6 && path[:6] == "/admin") ||
			(len(path) >= 4 && path[:4] == "/gui") ||
			(len(path) >= 5 && path[:5] == "/oidc") ||
			(len(path) >= 9 && path[:9] == "/webhooks") ||
			strings.HasPrefix(path, "/auth/sso") ||
			strings.HasPrefix(path, "/saml/idp/") ||
			path == "/scim" || (len(path) >= 6 && path[:6] == "/scim/") ||
			path == "/livez" || path == "/readyz" {
			c.Next()
			return
		}

		appIDStr := c.GetHeader(HeaderAppID)

		// If header is missing, check query parameter
		if appIDStr == "" {
			appIDStr = c.Query("app_id")
		}

		// If still missing, check if it's a social callback
		// Social callbacks carry app_id in the 'state' parameter which is handled by the handler
		if appIDStr == "" && strings.HasPrefix(path, "/auth") && strings.Contains(path, "/callback") {
			c.Next()
			return
		}

		// If still missing, return error
		if appIDStr == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "X-App-ID header is required"})
			return
		}

		// Validate UUID
		appID, err := uuid.Parse(appIDStr)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Invalid App ID"})
			return
		}

		c.Set(AppIDKey, appID)
		c.Next()
	}
}
