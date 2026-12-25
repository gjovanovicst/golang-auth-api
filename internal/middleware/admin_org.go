package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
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

// AdminOrgMembershipLookup lists an admin's organisation memberships. Implemented by
// admin.Repository.
type AdminOrgMembershipLookup interface {
	ListAdminOrgMemberships(adminID uuid.UUID) ([]models.AdminOrgMembership, error)
}

// guiSuperOnlyPath reports whether a GUI path is limited to super-admins.
func guiSuperOnlyPath(path string) bool {
	for _, prefix := range []string{
		"/gui/organizations",
		"/gui/permissions",
		"/gui/email-types",
		"/gui/settings",
		"/gui/monitoring",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

// guiOwnerOnlyPath reports whether a GUI path is limited to super-admins and org owners.
func guiOwnerOnlyPath(path string) bool {
	return path == "/gui/admins" || strings.HasPrefix(path, "/gui/admins/")
}

// guiPersonalPath reports whether the path is always available to an authenticated admin,
// even without an organisation membership (logout and personal account pages).
func guiPersonalPath(path string) bool {
	return path == "/gui/logout" || path == "/gui/my-account" || strings.HasPrefix(path, "/gui/my-account/")
}

// GUIOrgMiddleware resolves the active organization for an authenticated admin GUI
// request. The selected organization comes from the gui_active_org cookie (set by the
// organization selector), falling back to the default organization for super-admins and
// to one of the admin's memberships for org admins.
//
// Super-admins see every organization. Org admins only see organizations they are a
// member of (and only that organization's data); system-wide pages (organizations,
// permissions, email types, settings, monitoring) are super-admin only, and the admin
// membership page is limited to super-admins and org owners.
func GUIOrgMiddleware(lookup OrganizationLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		isSuper, _ := c.Get(web.GUISuperAdminKey)
		superAdmin, _ := isSuper.(bool)
		path := c.Request.URL.Path

		if !superAdmin {
			if guiSuperOnlyPath(path) {
				c.String(http.StatusForbidden,
					`<div class="alert alert-danger">This page is limited to super-admins.</div>`)
				c.Abort()
				return
			}

			adminIDStr := c.GetString(web.GUIAdminIDKey)
			adminID, parseErr := uuid.Parse(adminIDStr)
			var memberships []models.AdminOrgMembership
			if parseErr == nil {
				if membershipLookup, ok := lookup.(AdminOrgMembershipLookup); ok {
					var err error
					memberships, err = membershipLookup.ListAdminOrgMemberships(adminID)
					if err != nil {
						c.String(http.StatusInternalServerError,
							`<div class="alert alert-danger">Failed to load organization memberships.</div>`)
						c.Abort()
						return
					}
				}
			}

			if len(memberships) == 0 {
				if guiPersonalPath(path) {
					organization, err := resolveActiveOrganization(lookup, "")
					if err == nil {
						c.Set(web.ActiveOrganizationIDKey, organization.ID)
						c.Set(web.ActiveOrganizationNameKey, organization.Name)
					}
					c.Next()
					return
				}
				c.String(http.StatusForbidden,
					`<div class="alert alert-danger">You do not have access to any organization. Ask an organization owner to add you.</div>`)
				c.Abort()
				return
			}

			requested, _ := c.Cookie(web.AdminActiveOrgCookie)
			selectedID := defaultOrgUUID()
			selectedRole := ""
			found := false
			// Prefer the requested org when it is one of the memberships, then the default
			// org when it is a membership, then the first membership.
			for _, want := range []uuid.UUID{parseUUIDOrNil(requested), defaultOrgUUID()} {
				if want == uuid.Nil {
					continue
				}
				for _, membership := range memberships {
					if membership.OrganizationID == want {
						selectedID = want
						selectedRole = membership.Role
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				selectedID = memberships[0].OrganizationID
				selectedRole = memberships[0].Role
			}

			organization, err := lookup.GetOrganizationByID(selectedID.String())
			if err != nil {
				c.String(http.StatusInternalServerError,
					`<div class="alert alert-danger">The selected organization is not available.</div>`)
				c.Abort()
				return
			}
			if guiOwnerOnlyPath(path) && selectedRole != "owner" {
				c.String(http.StatusForbidden,
					`<div class="alert alert-danger">Only organization owners can manage admins.</div>`)
				c.Abort()
				return
			}
			c.Set(web.ActiveOrganizationIDKey, organization.ID)
			c.Set(web.ActiveOrganizationNameKey, organization.Name)
			c.Set(web.GUIOrgRoleKey, selectedRole)
			c.Next()
			return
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
		c.Set(web.GUIOrgRoleKey, "super")
		c.Next()
	}
}

func defaultOrgUUID() uuid.UUID {
	return uuid.MustParse(models.DefaultOrganizationID)
}

func parseUUIDOrNil(raw string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil
	}
	return id
}

// AdminOrgMiddleware resolves an optional X-Organization-ID header on admin API requests
// and stores it in the request context. Without the header the request keeps the global
// (super-admin) scope. Unknown ids are rejected rather than silently ignored.
//
// Organisation-bound admin keys implicitly target their organisation: a conflicting
// X-Organization-ID is rejected and the key's organisation becomes the active one.
func AdminOrgMiddleware(lookup OrganizationLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		requested := strings.TrimSpace(c.GetHeader(web.AdminOrganizationHeader))

		var keyOrganizationID uuid.UUID
		if raw, ok := c.Get(web.ApiKeyOrganizationIDKey); ok {
			keyOrganizationID, _ = raw.(uuid.UUID)
		}
		if keyOrganizationID != uuid.Nil {
			if requested != "" && requested != keyOrganizationID.String() {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "X-Organization-ID does not match the organization bound to this admin key"})
				return
			}
			organization, err := lookup.GetOrganizationByID(keyOrganizationID.String())
			if err != nil {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Organization bound to this admin key no longer exists"})
				return
			}
			c.Set(web.ActiveOrganizationIDKey, organization.ID)
			c.Set(web.ActiveOrganizationNameKey, organization.Name)
			c.Next()
			return
		}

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
