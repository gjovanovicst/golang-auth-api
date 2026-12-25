package middleware

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
)

// SCIMTokenAuthenticator resolves an active SCIM bearer token. *scim.Service implements it.
type SCIMTokenAuthenticator interface {
	AuthenticateToken(plaintext string) (*models.SCIMToken, error)
}

// SCIMAuthMiddleware authenticates SCIM 2.0 requests with an organisation-scoped bearer
// token and sets the SCIM organisation/token context. Failures use the RFC 7644 error
// envelope.
func SCIMAuthMiddleware(authenticator SCIMTokenAuthenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		token := ""
		if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
			token = strings.TrimSpace(authHeader[7:])
		}
		if token == "" {
			abortSCIMError(c, http.StatusUnauthorized, "invalidCredentials", "SCIM bearer token required")
			return
		}
		scimToken, err := authenticator.AuthenticateToken(token)
		if err != nil || scimToken == nil {
			abortSCIMError(c, http.StatusUnauthorized, "invalidCredentials", "Invalid or revoked SCIM token")
			return
		}
		c.Set(web.SCIMOrganizationIDKey, scimToken.OrganizationID.String())
		c.Set(web.SCIMTokenIDKey, scimToken.ID.String())
		c.Set(web.SCIMTokenLabelKey, scimToken.Label)
		c.Next()
	}
}

func abortSCIMError(c *gin.Context, status int, scimType, detail string) {
	c.Header("Content-Type", "application/scim+json; charset=utf-8")
	c.AbortWithStatusJSON(status, gin.H{
		"schemas":  []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
		"status":   strconv.Itoa(status),
		"scimType": scimType,
		"detail":   detail,
	})
}
