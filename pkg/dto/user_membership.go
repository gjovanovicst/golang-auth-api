package dto

import "time"

// UserAppMembershipResponse is a direct application membership of an organisation user.
type UserAppMembershipResponse struct {
	AppID     string    `json:"app_id"`
	AppName   string    `json:"app_name"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// UserTeamAccessResponse is application access inherited through a team role grant.
type UserTeamAccessResponse struct {
	AppID    string `json:"app_id"`
	AppName  string `json:"app_name"`
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
	RoleID   string `json:"role_id"`
	RoleName string `json:"role_name"`
}

// UserMembershipsResponse lists direct and team-derived application access of a user.
type UserMembershipsResponse struct {
	UserID      string                      `json:"user_id"`
	Memberships []UserAppMembershipResponse `json:"memberships"`
	TeamAccess  []UserTeamAccessResponse    `json:"team_access"`
}

// AddUserMembershipRequest grants an existing user direct access to an application.
type AddUserMembershipRequest struct {
	AppID string `json:"app_id" validate:"required"`
}
