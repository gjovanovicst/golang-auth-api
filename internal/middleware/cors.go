package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// splitTrimmed splits a comma-separated string and trims whitespace from each item,
// filtering out any empty entries.
func splitTrimmed(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// CORSMiddleware creates and configures CORS middleware from Viper settings.
// All values are read once at startup; a server restart is required to apply changes.
func CORSMiddleware() gin.HandlerFunc {
	config := cors.Config{
		AllowOrigins:     splitTrimmed(viper.GetString("CORS_ALLOWED_ORIGINS")),
		AllowMethods:     splitTrimmed(viper.GetString("CORS_ALLOWED_METHODS")),
		AllowHeaders:     splitTrimmed(viper.GetString("CORS_ALLOWED_HEADERS")),
		ExposeHeaders:    splitTrimmed(viper.GetString("CORS_EXPOSE_HEADERS")),
		AllowCredentials: viper.GetBool("CORS_ALLOW_CREDENTIALS"),
		MaxAge:           time.Duration(viper.GetInt("CORS_MAX_AGE_HOURS")) * time.Hour,
	}

	handler := cors.New(config)
	return func(c *gin.Context) {
		if isSAMLBrowserPost(c.Request) {
			c.Next()
			return
		}
		handler(c)
	}
}

// isSAMLBrowserPost reports whether the request is a SAML HTTP-POST binding message. The
// browser submits it from the IdP's or SP's page, so its Origin is another site (or "null")
// by design and the CORS origin list must not reject it. No CORS headers are added, so the
// other site still cannot read the response; signatures, the browser-bound login state and
// replay protection authenticate the message.
func isSAMLBrowserPost(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case len(parts) == 5 && parts[0] == "auth" && parts[1] == "sso" && parts[2] == "saml":
		return parts[4] == "acs"
	case len(parts) == 4 && parts[0] == "saml" && parts[1] == "idp":
		return parts[3] == "sso" || parts[3] == "slo"
	}
	return false
}
