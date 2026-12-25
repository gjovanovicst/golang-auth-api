package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
)

// OrganizationLookup resolves an organization by id. Implemented by admin.Repository.
type OrganizationLookup interface {
	GetOrganizationByID(id string) (*models.Organization, error)
}

// resolveActiveOrganization returns the requested organization when it exists, otherwise
// the default organization. A stale GUI cookie or a deleted organization must not lock the
// admin out.
func resolveActiveOrganization(lookup OrganizationLookup, requested string) (*models.Organization, error) {
	if requested = strings.TrimSpace(requested); requested != "" {
		if organization, err := lookup.GetOrganizationByID(requested); err == nil {
			return organization, nil
		}
	}
	return lookup.GetOrganizationByID(models.DefaultOrganizationID)
}

// GUIOrgMiddleware resolves the active organization for an authenticated admin GUI
// request. The selected organization comes from the gui_active_org cookie (set by the
// organization selector) and falls back to the default organization.
//
// Until org-scoped admin accounts and all admin surfaces are scoped (the following #88
// PRs), a non-super-admin may only reach logout and the personal account pages; every
// other GUI route returns 403. This keeps a manually created org-admin row from seeing
// unscoped global data.
func GUIOrgMiddleware(lookup OrganizationLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		isSuper, _ := c.Get(web.GUISuperAdminKey)
		superAdmin, _ := isSuper.(bool)

		if !superAdmin {
			path := c.Request.URL.Path
			if path != "/gui/logout" && !strings.HasPrefix(path, "/gui/my-account") {
				c.String(http.StatusForbidden,
					`<div class="alert alert-danger">Organisation-scoped admin access is not available yet.</div>`)
				c.Abort()
				return
			}
		}

		requested, _ := c.Cookie(web.AdminActiveOrgCookie)
		organization, err := resolveActiveOrganization(lookup, requested)
		if err != nil {
			c.String(http.StatusInternalServerError,
				`<div class="alert alert-danger">Default organization is not configured.</div>`)
			c.Abort()
			return
		}

		c.Set(web.ActiveOrganizationIDKey, organization.ID)
		c.Set(web.ActiveOrganizationNameKey, organization.Name)
		c.Next()
	}
}

// AdminOrgMiddleware resolves an optional X-Organization-ID header on admin API requests
// and stores it in the request context. Without the header the request keeps the global
// (super-admin) scope. Unknown ids are rejected rather than silently ignored.
func AdminOrgMiddleware(lookup OrganizationLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		requested := strings.TrimSpace(c.GetHeader(web.AdminOrganizationHeader))
		if requested == "" {
			c.Next()
			return
		}

		organization, err := lookup.GetOrganizationByID(requested)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Organization not found"})
			return
		}

		c.Set(web.ActiveOrganizationIDKey, organization.ID)
		c.Set(web.ActiveOrganizationNameKey, organization.Name)
		c.Next()
	}
}
