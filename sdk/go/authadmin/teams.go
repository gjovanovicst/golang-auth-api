package authadmin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// Team is an organisation-level team.
type Team struct {
	ID               string `json:"id"`
	OrganizationID   string `json:"organization_id"`
	OrganizationName string `json:"organization_name,omitempty"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	MemberCount      int64  `json:"member_count"`
	RoleCount        int64  `json:"role_count"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// TeamList is a paginated team list.
type TeamList struct {
	Data       []Team `json:"data"`
	Total      int64  `json:"total"`
	Page       int    `json:"page"`
	PageSize   int    `json:"page_size"`
	TotalPages int64  `json:"total_pages"`
}

// CreateTeamRequest creates an organisation team. OrganizationID is optional when the
// request has an active organisation (X-Organization-ID or an org-bound key).
type CreateTeamRequest struct {
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	OrganizationID string `json:"organization_id,omitempty"`
}

// UpdateTeamRequest updates a team's name and description.
type UpdateTeamRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// TeamMember is a member of a team.
type TeamMember struct {
	UserID  string `json:"user_id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	AppID   string `json:"app_id"`
	AppName string `json:"app_name"`
	AddedAt string `json:"added_at"`
}

// TeamMemberList wraps team members.
type TeamMemberList struct {
	Members []TeamMember `json:"members"`
}

// AddTeamMemberRequest adds an existing user to a team.
type AddTeamMemberRequest struct {
	UserID string `json:"user_id"`
}

// TeamRole is an application role grant inherited by a team.
type TeamRole struct {
	AppID      string `json:"app_id"`
	AppName    string `json:"app_name"`
	RoleID     string `json:"role_id"`
	RoleName   string `json:"role_name"`
	AssignedAt string `json:"assigned_at"`
}

// TeamRoleList wraps a team's role grants.
type TeamRoleList struct {
	Roles []TeamRole `json:"roles"`
}

// AssignTeamRoleRequest grants an application role to a team.
type AssignTeamRoleRequest struct {
	AppID  string `json:"app_id"`
	RoleID string `json:"role_id"`
}

// ListTeams lists organisation teams, optionally scoped by the active organisation.
func (c *Client) ListTeams(ctx context.Context, opts ListOptions) (*TeamList, error) {
	var response TeamList
	if err := c.request(ctx, http.MethodGet, "/admin/teams", opts.query(true), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateTeam creates an organisation team.
func (c *Client) CreateTeam(ctx context.Context, req CreateTeamRequest) (*Team, error) {
	var response Team
	if err := c.request(ctx, http.MethodPost, "/admin/teams", nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetTeam retrieves one team.
func (c *Client) GetTeam(ctx context.Context, teamID string) (*Team, error) {
	var response Team
	path := "/admin/teams/" + url.PathEscape(teamID)
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// UpdateTeam updates a team's name and description.
func (c *Client) UpdateTeam(ctx context.Context, teamID string, req UpdateTeamRequest) (*Team, error) {
	var response Team
	path := "/admin/teams/" + url.PathEscape(teamID)
	if err := c.request(ctx, http.MethodPut, path, nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// DeleteTeam deletes a team.
func (c *Client) DeleteTeam(ctx context.Context, teamID string) error {
	path := "/admin/teams/" + url.PathEscape(teamID)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// ListTeamMembers lists the members of one team.
func (c *Client) ListTeamMembers(ctx context.Context, teamID string) (*TeamMemberList, error) {
	var response TeamMemberList
	path := fmt.Sprintf("/admin/teams/%s/members", url.PathEscape(teamID))
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// AddTeamMember adds an existing user to a team.
func (c *Client) AddTeamMember(ctx context.Context, teamID string, req AddTeamMemberRequest) error {
	path := fmt.Sprintf("/admin/teams/%s/members", url.PathEscape(teamID))
	return c.request(ctx, http.MethodPost, path, nil, req, nil)
}

// RemoveTeamMember removes a user from a team.
func (c *Client) RemoveTeamMember(ctx context.Context, teamID, userID string) error {
	path := fmt.Sprintf(
		"/admin/teams/%s/members/%s",
		url.PathEscape(teamID),
		url.PathEscape(userID),
	)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// ListTeamRoles lists the application role grants of one team.
func (c *Client) ListTeamRoles(ctx context.Context, teamID string) (*TeamRoleList, error) {
	var response TeamRoleList
	path := fmt.Sprintf("/admin/teams/%s/roles", url.PathEscape(teamID))
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// AssignTeamRole grants an application role to a team.
func (c *Client) AssignTeamRole(ctx context.Context, teamID string, req AssignTeamRoleRequest) error {
	path := fmt.Sprintf("/admin/teams/%s/roles", url.PathEscape(teamID))
	return c.request(ctx, http.MethodPost, path, nil, req, nil)
}

// RemoveTeamRole removes an application role grant from a team.
func (c *Client) RemoveTeamRole(ctx context.Context, teamID, appID, roleID string) error {
	path := fmt.Sprintf(
		"/admin/teams/%s/roles/%s/%s",
		url.PathEscape(teamID),
		url.PathEscape(appID),
		url.PathEscape(roleID),
	)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}
