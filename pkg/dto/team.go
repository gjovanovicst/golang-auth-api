package dto

import "time"

// TeamResponse is an organisation-level team.
type TeamResponse struct {
	ID               string    `json:"id"`
	OrganizationID   string    `json:"organization_id"`
	OrganizationName string    `json:"organization_name,omitempty"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	MemberCount      int64     `json:"member_count"`
	RoleCount        int64     `json:"role_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// CreateTeamRequest creates an organisation team. OrganizationID is optional when the
// request has an active organization (X-Organization-ID or org-bound key); otherwise the
// default organization is used for legacy super-admin callers.
type CreateTeamRequest struct {
	Name           string `json:"name" validate:"required,max=100"`
	Description    string `json:"description,omitempty"`
	OrganizationID string `json:"organization_id,omitempty"`
}

// UpdateTeamRequest updates a team's name and description.
type UpdateTeamRequest struct {
	Name        string `json:"name" validate:"required,max=100"`
	Description string `json:"description,omitempty"`
}

// TeamMemberResponse is a member of a team.
type TeamMemberResponse struct {
	UserID  string    `json:"user_id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	AppID   string    `json:"app_id"`
	AppName string    `json:"app_name"`
	AddedAt time.Time `json:"added_at"`
}

// AddTeamMemberRequest adds an existing user to a team.
type AddTeamMemberRequest struct {
	UserID string `json:"user_id" validate:"required"`
}

// TeamRoleResponse is a role grant on an application inherited by a team.
type TeamRoleResponse struct {
	AppID      string    `json:"app_id"`
	AppName    string    `json:"app_name"`
	RoleID     string    `json:"role_id"`
	RoleName   string    `json:"role_name"`
	AssignedAt time.Time `json:"assigned_at"`
}

// AssignTeamRoleRequest grants an application role to a team.
type AssignTeamRoleRequest struct {
	AppID  string `json:"app_id" validate:"required"`
	RoleID string `json:"role_id" validate:"required"`
}
