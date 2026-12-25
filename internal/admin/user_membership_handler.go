package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// userForMembershipAPI loads a user and checks that the active organisation (if any)
// matches the user's organisation. It records the user's organisation as audit context
// for mutations.
func (h *Handler) userForMembershipAPI(c *gin.Context, userIDStr string, forMutation bool) (uuid.UUID, uuid.UUID, bool) {
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid user ID"})
		return uuid.Nil, uuid.Nil, false
	}
	organizationID, err := h.Repo.GetUserOrganizationID(userID.String())
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "User not found"})
		} else {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load user"})
		}
		return uuid.Nil, uuid.Nil, false
	}
	if active := activeOrganizationID(c); active != uuid.Nil && active != organizationID {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "User not found"})
		return uuid.Nil, uuid.Nil, false
	}
	if forMutation {
		h.setTeamAuditOrganization(c, organizationID)
	}
	return userID, organizationID, true
}

// ListUserMemberships lists a user's direct memberships and team-derived application access.
// @Summary List user application access
// @Description Lists direct memberships and application access inherited through team role grants. X-Organization-ID (or an org-bound key) must match the user's organisation.
// @Tags Admin - Users
// @Produce json
// @Param id path string true "User ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.UserMembershipsResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/users/{id}/memberships [get]
func (h *Handler) ListUserMemberships(c *gin.Context) {
	userID, _, ok := h.userForMembershipAPI(c, c.Param("id"), false)
	if !ok {
		return
	}
	memberships, err := h.Repo.ListUserAppMemberships(userID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list memberships"})
		return
	}
	teamAccess, err := h.Repo.ListUserTeamAppAccess(userID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list team access"})
		return
	}
	response := dto.UserMembershipsResponse{
		UserID:      userID.String(),
		Memberships: make([]dto.UserAppMembershipResponse, 0, len(memberships)),
		TeamAccess:  make([]dto.UserTeamAccessResponse, 0, len(teamAccess)),
	}
	for _, m := range memberships {
		response.Memberships = append(response.Memberships, dto.UserAppMembershipResponse{
			AppID:     m.AppID.String(),
			AppName:   m.AppName,
			Source:    m.Source,
			CreatedAt: m.CreatedAt,
		})
	}
	for _, t := range teamAccess {
		response.TeamAccess = append(response.TeamAccess, dto.UserTeamAccessResponse{
			AppID:    t.AppID.String(),
			AppName:  t.AppName,
			TeamID:   t.TeamID.String(),
			TeamName: t.TeamName,
			RoleID:   t.RoleID.String(),
			RoleName: t.RoleName,
		})
	}
	c.JSON(http.StatusOK, response)
}

// AddUserMembership grants an existing organisation user direct access to an application.
// @Summary Grant application access
// @Description Adds a direct app membership for an organisation user; this is prepared for the org-identity auth switch and is audited now.
// @Tags Admin - Users
// @Accept json
// @Produce json
// @Param id path string true "User ID"
// @Param request body dto.AddUserMembershipRequest true "Application to grant"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/users/{id}/memberships [post]
func (h *Handler) AddUserMembership(c *gin.Context) {
	userID, organizationID, ok := h.userForMembershipAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	var req dto.AddUserMembershipRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	appID, err := uuid.Parse(strings.TrimSpace(req.AppID))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	belongs, err := h.Repo.AppBelongsToOrganization(appID.String(), organizationID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to validate application"})
		return
	}
	if !belongs {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found in this organization"})
		return
	}
	if exists, _ := h.Repo.UserAppMembershipExists(userID.String(), appID.String()); exists {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "User already has access to this application"})
		return
	}
	if err := h.Repo.AddUserAppMembership(userID.String(), appID.String(), "admin"); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to grant application access"})
		return
	}
	if h.WebhookService != nil {
		h.WebhookService.Dispatch(appID, "user.membership_added", map[string]interface{}{
			"user_id": userID.String(),
		})
	}
	c.JSON(http.StatusCreated, gin.H{"message": "Application access granted"})
}

// RemoveUserMembership removes a user's direct access to an application. Team-derived
// access is managed through teams and is not removed here.
// @Summary Revoke direct application access
// @Tags Admin - Users
// @Produce json
// @Param id path string true "User ID"
// @Param app_id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 204
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/users/{id}/memberships/{app_id} [delete]
func (h *Handler) RemoveUserMembership(c *gin.Context) {
	userID, _, ok := h.userForMembershipAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid application ID"})
		return
	}
	removed, err := h.Repo.RemoveUserAppMembership(userID.String(), appID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to revoke application access"})
		return
	}
	if !removed {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Direct application membership not found"})
		return
	}
	if hasAccess, _ := h.Repo.UserHasAppAccess(userID.String(), appID.String()); !hasAccess {
		invalidateUserAppAccess(h.RBACService, appID.String(), userID.String())
	}
	if h.WebhookService != nil {
		h.WebhookService.Dispatch(appID, "user.membership_removed", map[string]interface{}{
			"user_id": userID.String(),
		})
	}
	c.Status(http.StatusNoContent)
}
