package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *GUIHandler) renderUserMembershipsPanel(c *gin.Context, userID, errMsg string) {
	memberships, err := h.Repo.ListUserAppMemberships(userID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load application access.</div>`)
		return
	}
	teamAccess, err := h.Repo.ListUserTeamAppAccess(userID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load team access.</div>`)
		return
	}
	apps, _ := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	direct := make(map[string]bool, len(memberships))
	for _, m := range memberships {
		direct[m.AppID.String()] = true
	}
	availableApps := make([]AppWithTenant, 0, len(apps))
	for _, app := range apps {
		if !direct[app.ID.String()] {
			availableApps = append(availableApps, app)
		}
	}
	c.HTML(http.StatusOK, "user_memberships_panel", gin.H{
		"UserID":      userID,
		"Memberships": memberships,
		"TeamAccess":  teamAccess,
		"Apps":        availableApps,
		"CSRFToken":   getCSRFToken(c),
		"Error":       errMsg,
	})
}

// UserMembershipsPanel renders the application access panel for a user.
// GET /gui/users/:id/memberships
func (h *GUIHandler) UserMembershipsPanel(c *gin.Context) {
	userID := c.Param("id")
	if !h.userInActiveOrganization(c, userID) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">User not found.</div>`)
		return
	}
	h.renderUserMembershipsPanel(c, userID, "")
}

// UserAddMembership grants a user direct access to an application of the active org.
// POST /gui/users/:id/memberships
func (h *GUIHandler) UserAddMembership(c *gin.Context) {
	userID := c.Param("id")
	if !h.userInActiveOrganization(c, userID) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">User not found.</div>`)
		return
	}
	appID := strings.TrimSpace(c.PostForm("app_id"))
	if appID == "" || !h.appInActiveOrganization(c, appID) {
		h.renderUserMembershipsPanel(c, userID, "Select an application of the active organization")
		return
	}
	if exists, _ := h.Repo.UserAppMembershipExists(userID, appID); exists {
		h.renderUserMembershipsPanel(c, userID, "User already has direct access to this application")
		return
	}
	if err := h.Repo.AddUserAppMembership(userID, appID, "admin"); err != nil {
		h.renderUserMembershipsPanel(c, userID, "Failed to grant application access")
		return
	}
	if h.WebhookService != nil {
		if parsedAppID, err := uuid.Parse(appID); err == nil {
			h.WebhookService.Dispatch(parsedAppID, "user.membership_added", map[string]interface{}{
				"user_id": userID,
			})
		}
	}
	h.renderUserMembershipsPanel(c, userID, "")
}

// UserRemoveMembership removes a user's direct access to an application.
// DELETE /gui/users/:id/memberships/:app_id
func (h *GUIHandler) UserRemoveMembership(c *gin.Context) {
	userID := c.Param("id")
	if !h.userInActiveOrganization(c, userID) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">User not found.</div>`)
		return
	}
	appID := c.Param("app_id")
	if !h.appInActiveOrganization(c, appID) {
		h.renderUserMembershipsPanel(c, userID, "Application not found in the active organization")
		return
	}
	removed, err := h.Repo.RemoveUserAppMembership(userID, appID)
	if err != nil {
		h.renderUserMembershipsPanel(c, userID, "Failed to revoke application access")
		return
	}
	if !removed {
		h.renderUserMembershipsPanel(c, userID, "Direct application access not found")
		return
	}
	if hasAccess, _ := h.Repo.UserHasAppAccess(userID, appID); !hasAccess {
		invalidateUserAppAccess(h.RBACService, appID, userID)
	}
	if h.WebhookService != nil {
		if parsedAppID, err := uuid.Parse(appID); err == nil {
			h.WebhookService.Dispatch(parsedAppID, "user.membership_removed", map[string]interface{}{
				"user_id": userID,
			})
		}
	}
	h.renderUserMembershipsPanel(c, userID, "")
}
