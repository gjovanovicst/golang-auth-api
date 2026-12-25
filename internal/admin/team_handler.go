package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func teamResponseFromItem(item TeamListItem) dto.TeamResponse {
	return dto.TeamResponse{
		ID:               item.ID.String(),
		OrganizationID:   item.OrganizationID.String(),
		OrganizationName: item.OrganizationName,
		Name:             item.Name,
		Description:      item.Description,
		MemberCount:      item.MemberCount,
		RoleCount:        item.RoleCount,
		CreatedAt:        item.CreatedAt,
		UpdatedAt:        item.UpdatedAt,
	}
}

func (h *Handler) setTeamAuditOrganization(c *gin.Context, organizationID uuid.UUID) {
	c.Set(web.ActiveOrganizationIDKey, organizationID)
	if org, err := h.Repo.GetOrganizationByID(organizationID.String()); err == nil {
		c.Set(web.ActiveOrganizationNameKey, org.Name)
	}
}

// teamForAPI loads a team and checks the active-organization access. It also records the
// team's organization as the audit context for mutations.
func (h *Handler) teamForAPI(c *gin.Context, id string, forMutation bool) (*models.Team, bool) {
	teamID, err := uuid.Parse(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid team ID"})
		return nil, false
	}
	team, err := h.Repo.GetTeamByID(teamID.String())
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Team not found"})
		return nil, false
	}
	if active := activeOrganizationID(c); active != uuid.Nil && active != team.OrganizationID {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Team not found"})
		return nil, false
	}
	if forMutation {
		h.setTeamAuditOrganization(c, team.OrganizationID)
	}
	return team, true
}

// ListTeams lists teams, optionally scoped by the active organization.
// @Summary List teams
// @Description Lists organization-level teams. X-Organization-ID (or an org-bound key) scopes the list; without it a super-admin sees all teams.
// @Tags Admin - Teams
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param search query string false "Search by team name"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams [get]
func (h *Handler) ListTeams(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	teams, total, err := h.Repo.ListTeams(activeOrganizationIDString(c), strings.TrimSpace(c.Query("search")), page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list teams"})
		return
	}
	response := make([]dto.TeamResponse, 0, len(teams))
	for _, team := range teams {
		response = append(response, teamResponseFromItem(team))
	}
	c.JSON(http.StatusOK, gin.H{
		"data":        response,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": (total + int64(pageSize) - 1) / int64(pageSize),
	})
}

// CreateTeam creates a team in an organization.
// @Summary Create a team
// @Description Create an organization-level team. The organization comes from the active scope (or body organization_id; default organization for legacy super-admin calls).
// @Tags Admin - Teams
// @Accept json
// @Produce json
// @Param request body dto.CreateTeamRequest true "Team data"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} dto.TeamResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams [post]
func (h *Handler) CreateTeam(c *gin.Context) {
	var req dto.CreateTeamRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Team name is required"})
		return
	}

	requestedOrg := uuid.Nil
	if strings.TrimSpace(req.OrganizationID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(req.OrganizationID))
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid organization ID"})
			return
		}
		requestedOrg = parsed
	}
	activeOrg := activeOrganizationID(c)
	organizationID := uuid.MustParse(models.DefaultOrganizationID)
	switch {
	case activeOrg != uuid.Nil:
		if requestedOrg != uuid.Nil && requestedOrg != activeOrg {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "organization_id does not match the active organization"})
			return
		}
		organizationID = activeOrg
	case requestedOrg != uuid.Nil:
		organizationID = requestedOrg
	}
	organization, err := h.Repo.GetOrganizationByID(organizationID.String())
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Organization not found"})
		return
	}
	h.setTeamAuditOrganization(c, organization.ID)

	if existing, _ := h.Repo.GetTeamByName(organization.ID.String(), name); existing != nil {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "A team with this name already exists in the organization"})
		return
	}
	team := &models.Team{
		OrganizationID: organization.ID,
		Name:           name,
		Description:    strings.TrimSpace(req.Description),
	}
	if err := h.Repo.CreateTeam(team); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create team"})
		return
	}
	c.JSON(http.StatusCreated, dto.TeamResponse{
		ID:               team.ID.String(),
		OrganizationID:   organization.ID.String(),
		OrganizationName: organization.Name,
		Name:             team.Name,
		Description:      team.Description,
		CreatedAt:        team.CreatedAt,
		UpdatedAt:        team.UpdatedAt,
	})
}

// GetTeam returns one team.
// @Summary Get a team
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.TeamResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id} [get]
func (h *Handler) GetTeam(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), false)
	if !ok {
		return
	}
	organization, _ := h.Repo.GetOrganizationByID(team.OrganizationID.String())
	organizationName := ""
	if organization != nil {
		organizationName = organization.Name
	}
	members, _ := h.Repo.ListTeamMembers(team.ID.String())
	roles, _ := h.Repo.ListTeamRoles(team.ID.String())
	c.JSON(http.StatusOK, dto.TeamResponse{
		ID:               team.ID.String(),
		OrganizationID:   team.OrganizationID.String(),
		OrganizationName: organizationName,
		Name:             team.Name,
		Description:      team.Description,
		MemberCount:      int64(len(members)),
		RoleCount:        int64(len(roles)),
		CreatedAt:        team.CreatedAt,
		UpdatedAt:        team.UpdatedAt,
	})
}

// UpdateTeam updates a team's name and description.
// @Summary Update a team
// @Tags Admin - Teams
// @Accept json
// @Produce json
// @Param id path string true "Team ID"
// @Param request body dto.UpdateTeamRequest true "Team data"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.TeamResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id} [put]
func (h *Handler) UpdateTeam(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	var req dto.UpdateTeamRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Team name is required"})
		return
	}
	if existing, _ := h.Repo.GetTeamByName(team.OrganizationID.String(), name); existing != nil && existing.ID != team.ID {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "A team with this name already exists in the organization"})
		return
	}
	if err := h.Repo.UpdateTeam(team.ID.String(), name, strings.TrimSpace(req.Description)); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update team"})
		return
	}
	updated, err := h.Repo.GetTeamByID(team.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load team"})
		return
	}
	organization, _ := h.Repo.GetOrganizationByID(team.OrganizationID.String())
	orgName := ""
	if organization != nil {
		orgName = organization.Name
	}
	c.JSON(http.StatusOK, dto.TeamResponse{
		ID:               updated.ID.String(),
		OrganizationID:   updated.OrganizationID.String(),
		OrganizationName: orgName,
		Name:             updated.Name,
		Description:      updated.Description,
		CreatedAt:        updated.CreatedAt,
		UpdatedAt:        updated.UpdatedAt,
	})
}

// DeleteTeam deletes a team and its member/role grants.
// @Summary Delete a team
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 204
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id} [delete]
func (h *Handler) DeleteTeam(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	memberIDs, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	appIDs, _ := h.Repo.ListTeamRoleAppIDs(team.ID.String())
	if err := h.Repo.DeleteTeam(team.ID.String()); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete team"})
		return
	}
	invalidateUsersForApps(h.RBACService, memberIDs, appIDs)
	c.Status(http.StatusNoContent)
}

// ListTeamMembers lists a team's members.
// @Summary List team members
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/members [get]
func (h *Handler) ListTeamMembers(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), false)
	if !ok {
		return
	}
	members, err := h.Repo.ListTeamMembers(team.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list team members"})
		return
	}
	response := make([]dto.TeamMemberResponse, 0, len(members))
	for _, member := range members {
		response = append(response, dto.TeamMemberResponse{
			UserID:  member.UserID.String(),
			Email:   member.Email,
			Name:    member.Name,
			AppID:   member.AppID.String(),
			AppName: member.AppName,
			AddedAt: member.AddedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"members": response})
}

// AddTeamMember adds a user to a team.
// @Summary Add a team member
// @Tags Admin - Teams
// @Accept json
// @Produce json
// @Param id path string true "Team ID"
// @Param request body dto.AddTeamMemberRequest true "User to add"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/members [post]
func (h *Handler) AddTeamMember(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	var req dto.AddTeamMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	userID, err := uuid.Parse(strings.TrimSpace(req.UserID))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid user_id"})
		return
	}
	if !h.userBelongsToTeamOrganization(c, userID, team.OrganizationID) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "User not found in this organization"})
		return
	}
	if exists, _ := h.Repo.TeamMemberExists(team.ID.String(), userID.String()); exists {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "User is already a member of this team"})
		return
	}
	if err := h.Repo.AddTeamMember(team.ID, userID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to add team member"})
		return
	}
	invalidateTeamMemberForTeamApps(h.RBACService, h.Repo, team.ID.String(), userID)
	c.JSON(http.StatusCreated, gin.H{"message": "Team member added"})
}

// RemoveTeamMember removes a user from a team.
// @Summary Remove a team member
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param user_id path string true "User ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 204
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/members/{user_id} [delete]
func (h *Handler) RemoveTeamMember(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	userID, err := uuid.Parse(c.Param("user_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid user ID"})
		return
	}
	if exists, _ := h.Repo.TeamMemberExists(team.ID.String(), userID.String()); !exists {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Team member not found"})
		return
	}
	if err := h.Repo.RemoveTeamMember(team.ID, userID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove team member"})
		return
	}
	invalidateTeamMemberForTeamApps(h.RBACService, h.Repo, team.ID.String(), userID)
	c.Status(http.StatusNoContent)
}

// ListTeamRoles lists a team's application role grants.
// @Summary List team role grants
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/roles [get]
func (h *Handler) ListTeamRoles(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), false)
	if !ok {
		return
	}
	roles, err := h.Repo.ListTeamRoles(team.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list team roles"})
		return
	}
	response := make([]dto.TeamRoleResponse, 0, len(roles))
	for _, role := range roles {
		response = append(response, dto.TeamRoleResponse{
			AppID:      role.AppID.String(),
			AppName:    role.AppName,
			RoleID:     role.RoleID.String(),
			RoleName:   role.RoleName,
			AssignedAt: role.AssignedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"roles": response})
}

// AssignTeamRole grants an application role to a team.
// @Summary Grant a team role
// @Tags Admin - Teams
// @Accept json
// @Produce json
// @Param id path string true "Team ID"
// @Param request body dto.AssignTeamRoleRequest true "Application role"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/roles [post]
func (h *Handler) AssignTeamRole(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	var req dto.AssignTeamRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	appID, err := uuid.Parse(strings.TrimSpace(req.AppID))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	roleID, err := uuid.Parse(strings.TrimSpace(req.RoleID))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid role_id"})
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) || !h.appBelongsToOrganization(appID.String(), team.OrganizationID.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found in this organization"})
		return
	}
	if ok, _ := h.Repo.RoleBelongsToApp(roleID.String(), appID.String()); !ok {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Role not found in this application"})
		return
	}
	if exists, _ := h.Repo.TeamRoleExists(team.ID.String(), appID.String(), roleID.String()); exists {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Role is already granted to this team"})
		return
	}
	if err := h.Repo.AssignTeamRole(team.ID, appID, roleID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to grant team role"})
		return
	}
	members, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	invalidateUsersForApps(h.RBACService, members, []string{appID.String()})
	c.JSON(http.StatusCreated, gin.H{"message": "Team role granted"})
}

// RemoveTeamRole removes an application role grant from a team.
// @Summary Remove a team role grant
// @Tags Admin - Teams
// @Produce json
// @Param id path string true "Team ID"
// @Param app_id path string true "Application ID"
// @Param role_id path string true "Role ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 204
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/teams/{id}/roles/{app_id}/{role_id} [delete]
func (h *Handler) RemoveTeamRole(c *gin.Context) {
	team, ok := h.teamForAPI(c, c.Param("id"), true)
	if !ok {
		return
	}
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid application ID"})
		return
	}
	roleID, err := uuid.Parse(c.Param("role_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid role ID"})
		return
	}
	if exists, _ := h.Repo.TeamRoleExists(team.ID.String(), appID.String(), roleID.String()); !exists {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Team role grant not found"})
		return
	}
	if err := h.Repo.RemoveTeamRole(team.ID, appID, roleID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove team role"})
		return
	}
	members, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	invalidateUsersForApps(h.RBACService, members, []string{appID.String()})
	c.Status(http.StatusNoContent)
}

func (h *Handler) userBelongsToTeamOrganization(c *gin.Context, userID, organizationID uuid.UUID) bool {
	belongs, err := h.Repo.UserBelongsToOrganization(userID.String(), organizationID.String())
	return err == nil && belongs
}

func (h *Handler) appBelongsToOrganization(appID, organizationID string) bool {
	belongs, err := h.Repo.AppBelongsToOrganization(appID, organizationID)
	return err == nil && belongs
}
