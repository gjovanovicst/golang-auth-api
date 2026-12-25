package admin

import (
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// TeamsPage renders the organization teams page.
// GET /gui/teams
func (h *GUIHandler) TeamsPage(c *gin.Context) {
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "teams",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"ActiveOrgName": activeOrganizationName(c),
		},
	}
	c.HTML(http.StatusOK, "teams", data)
}

// teamForGUI loads a team and checks that it belongs to the active GUI organization.
func (h *GUIHandler) teamForGUI(c *gin.Context, id string) (*models.Team, bool) {
	team, err := h.Repo.GetTeamByID(id)
	if err != nil || team.OrganizationID.String() != guiActiveOrganizationID(c) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Team not found.</div>`)
		return nil, false
	}
	return team, true
}

func (h *GUIHandler) renderTeamList(c *gin.Context, page int, search string) {
	if page < 1 {
		page = 1
	}
	pageSize := 20
	teams, total, err := h.Repo.ListTeams(guiActiveOrganizationID(c), search, page, pageSize)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load teams.</div>`)
		return
	}
	c.HTML(http.StatusOK, "team_list", gin.H{
		"Teams":      teams,
		"Page":       page,
		"TotalPages": int(math.Ceil(float64(total) / float64(pageSize))),
		"Total":      total,
		"Search":     search,
		"CSRFToken":  getCSRFToken(c),
	})
}

// TeamFormCancel clears the team form container.
// GET /gui/teams/form-cancel
func (h *GUIHandler) TeamFormCancel(c *gin.Context) {
	c.String(http.StatusOK, "")
}

// TeamList renders the team table partial.
// GET /gui/teams/list
func (h *GUIHandler) TeamList(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	h.renderTeamList(c, page, strings.TrimSpace(c.Query("search")))
}

// TeamCreateForm renders the create-team form partial.
// GET /gui/teams/new
func (h *GUIHandler) TeamCreateForm(c *gin.Context) {
	c.HTML(http.StatusOK, "team_form", gin.H{
		"CSRFToken": getCSRFToken(c),
		"OrgName":   activeOrganizationName(c),
	})
}

// TeamCreate creates a team in the active organization.
// POST /gui/teams
func (h *GUIHandler) TeamCreate(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	description := strings.TrimSpace(c.PostForm("description"))
	fail := func(msg string) {
		c.HTML(http.StatusBadRequest, "team_form", gin.H{
			"CSRFToken":   getCSRFToken(c),
			"OrgName":     activeOrganizationName(c),
			"Name":        name,
			"Description": description,
			"Error":       msg,
		})
	}
	if name == "" {
		fail("Team name is required")
		return
	}
	orgID := guiActiveOrganizationID(c)
	if existing, _ := h.Repo.GetTeamByName(orgID, name); existing != nil {
		fail("A team with this name already exists in the organization")
		return
	}
	team := &models.Team{
		OrganizationID: uuid.MustParse(orgID),
		Name:           name,
		Description:    description,
	}
	if err := h.Repo.CreateTeam(team); err != nil {
		fail("Failed to create team")
		return
	}
	c.Header("HX-Trigger", "teamListRefresh")
	c.String(http.StatusOK,
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Team created.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// TeamEditForm renders the edit-team form partial.
// GET /gui/teams/:id/edit
func (h *GUIHandler) TeamEditForm(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	c.HTML(http.StatusOK, "team_form", gin.H{
		"CSRFToken":   getCSRFToken(c),
		"IsEdit":      true,
		"ID":          team.ID.String(),
		"Name":        team.Name,
		"Description": team.Description,
		"OrgName":     activeOrganizationName(c),
	})
}

// TeamUpdate updates a team.
// PUT /gui/teams/:id
func (h *GUIHandler) TeamUpdate(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	name := strings.TrimSpace(c.PostForm("name"))
	description := strings.TrimSpace(c.PostForm("description"))
	fail := func(msg string) {
		c.HTML(http.StatusBadRequest, "team_form", gin.H{
			"CSRFToken":   getCSRFToken(c),
			"IsEdit":      true,
			"ID":          team.ID.String(),
			"Name":        name,
			"Description": description,
			"OrgName":     activeOrganizationName(c),
			"Error":       msg,
		})
	}
	if name == "" {
		fail("Team name is required")
		return
	}
	if existing, _ := h.Repo.GetTeamByName(team.OrganizationID.String(), name); existing != nil && existing.ID != team.ID {
		fail("A team with this name already exists in the organization")
		return
	}
	if err := h.Repo.UpdateTeam(team.ID.String(), name, description); err != nil {
		fail("Failed to update team")
		return
	}
	c.Header("HX-Trigger", "teamListRefresh")
	c.String(http.StatusOK,
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Team updated.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// TeamDelete deletes a team and renders the refreshed list.
// DELETE /gui/teams/:id
func (h *GUIHandler) TeamDelete(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	memberIDs, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	appIDs, _ := h.Repo.ListTeamRoleAppIDs(team.ID.String())
	if err := h.Repo.DeleteTeam(team.ID.String()); err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to delete team.</div>`)
		return
	}
	invalidateUsersForApps(h.RBACService, memberIDs, appIDs)
	h.renderTeamList(c, 1, "")
}

// TeamMembersPanel renders the members panel for a team.
// GET /gui/teams/:id/members
func (h *GUIHandler) TeamMembersPanel(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	h.renderTeamMembersPanel(c, team, "")
}

func (h *GUIHandler) renderTeamMembersPanel(c *gin.Context, team *models.Team, errMsg string) {
	members, err := h.Repo.ListTeamMembers(team.ID.String())
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load team members.</div>`)
		return
	}
	users, _ := h.Repo.ListOrganizationUsers(guiActiveOrganizationID(c), 500)
	c.HTML(http.StatusOK, "team_members_panel", gin.H{
		"Team":      team,
		"Members":   members,
		"Users":     users,
		"CSRFToken": getCSRFToken(c),
		"Error":     errMsg,
	})
}

// TeamAddMember adds a member to a team.
// POST /gui/teams/:id/members
func (h *GUIHandler) TeamAddMember(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	userID, err := uuid.Parse(strings.TrimSpace(c.PostForm("user_id")))
	if err != nil {
		h.renderTeamMembersPanel(c, team, "Select a valid user")
		return
	}
	if belongs, _ := h.Repo.UserBelongsToOrganization(userID.String(), team.OrganizationID.String()); !belongs {
		h.renderTeamMembersPanel(c, team, "User not found in this organization")
		return
	}
	if exists, _ := h.Repo.TeamMemberExists(team.ID.String(), userID.String()); exists {
		h.renderTeamMembersPanel(c, team, "User is already a member of this team")
		return
	}
	if err := h.Repo.AddTeamMember(team.ID, userID); err != nil {
		h.renderTeamMembersPanel(c, team, "Failed to add team member")
		return
	}
	invalidateTeamMemberForTeamApps(h.RBACService, h.Repo, team.ID.String(), userID)
	c.Header("HX-Trigger", "teamListRefresh")
	h.renderTeamMembersPanel(c, team, "")
}

// TeamRemoveMember removes a member from a team.
// DELETE /gui/teams/:id/members/:user_id
func (h *GUIHandler) TeamRemoveMember(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	userID, err := uuid.Parse(c.Param("user_id"))
	if err != nil {
		h.renderTeamMembersPanel(c, team, "Invalid user ID")
		return
	}
	if exists, _ := h.Repo.TeamMemberExists(team.ID.String(), userID.String()); !exists {
		h.renderTeamMembersPanel(c, team, "Team member not found")
		return
	}
	if err := h.Repo.RemoveTeamMember(team.ID, userID); err != nil {
		h.renderTeamMembersPanel(c, team, "Failed to remove team member")
		return
	}
	invalidateTeamMemberForTeamApps(h.RBACService, h.Repo, team.ID.String(), userID)
	c.Header("HX-Trigger", "teamListRefresh")
	h.renderTeamMembersPanel(c, team, "")
}

// TeamRolesPanel renders the role-grants panel for a team.
// GET /gui/teams/:id/roles
func (h *GUIHandler) TeamRolesPanel(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	h.renderTeamRolesPanel(c, team, "")
}

func (h *GUIHandler) renderTeamRolesPanel(c *gin.Context, team *models.Team, errMsg string) {
	roles, err := h.Repo.ListTeamRoles(team.ID.String())
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load team roles.</div>`)
		return
	}
	apps, _ := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	c.HTML(http.StatusOK, "team_roles_panel", gin.H{
		"Team":      team,
		"Roles":     roles,
		"Apps":      apps,
		"CSRFToken": getCSRFToken(c),
		"Error":     errMsg,
	})
}

// TeamAssignRole grants an application role to a team.
// POST /gui/teams/:id/roles
func (h *GUIHandler) TeamAssignRole(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	appID, err := uuid.Parse(strings.TrimSpace(c.PostForm("app_id")))
	if err != nil {
		h.renderTeamRolesPanel(c, team, "Select an application")
		return
	}
	roleID, err := uuid.Parse(strings.TrimSpace(c.PostForm("role_id")))
	if err != nil {
		h.renderTeamRolesPanel(c, team, "Select a role")
		return
	}
	if belongs, _ := h.Repo.AppBelongsToOrganization(appID.String(), team.OrganizationID.String()); !belongs {
		h.renderTeamRolesPanel(c, team, "Application not found in this organization")
		return
	}
	if ok, _ := h.Repo.RoleBelongsToApp(roleID.String(), appID.String()); !ok {
		h.renderTeamRolesPanel(c, team, "Role not found in this application")
		return
	}
	if exists, _ := h.Repo.TeamRoleExists(team.ID.String(), appID.String(), roleID.String()); exists {
		h.renderTeamRolesPanel(c, team, "Role is already granted to this team")
		return
	}
	if err := h.Repo.AssignTeamRole(team.ID, appID, roleID); err != nil {
		h.renderTeamRolesPanel(c, team, "Failed to grant team role")
		return
	}
	members, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	invalidateUsersForApps(h.RBACService, members, []string{appID.String()})
	c.Header("HX-Trigger", "teamListRefresh")
	h.renderTeamRolesPanel(c, team, "")
}

// TeamRemoveRole removes an application role grant from a team.
// DELETE /gui/teams/:id/roles/:app_id/:role_id
func (h *GUIHandler) TeamRemoveRole(c *gin.Context) {
	team, ok := h.teamForGUI(c, c.Param("id"))
	if !ok {
		return
	}
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		h.renderTeamRolesPanel(c, team, "Invalid application ID")
		return
	}
	roleID, err := uuid.Parse(c.Param("role_id"))
	if err != nil {
		h.renderTeamRolesPanel(c, team, "Invalid role ID")
		return
	}
	if exists, _ := h.Repo.TeamRoleExists(team.ID.String(), appID.String(), roleID.String()); !exists {
		h.renderTeamRolesPanel(c, team, "Team role grant not found")
		return
	}
	if err := h.Repo.RemoveTeamRole(team.ID, appID, roleID); err != nil {
		h.renderTeamRolesPanel(c, team, "Failed to remove team role")
		return
	}
	members, _ := h.Repo.ListTeamMemberIDs(team.ID.String())
	invalidateUsersForApps(h.RBACService, members, []string{appID.String()})
	c.Header("HX-Trigger", "teamListRefresh")
	h.renderTeamRolesPanel(c, team, "")
}
