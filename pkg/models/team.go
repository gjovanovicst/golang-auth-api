package models

import (
	"time"

	"github.com/google/uuid"
)

// Team is an organisation-level group of end users. Teams do not own tenants or
// applications; they receive RBAC roles on applications, and their members inherit those
// roles. SCIM Groups map to teams (v2.0).
type Team struct {
	ID             uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID uuid.UUID `gorm:"type:uuid;not null;index;uniqueIndex:idx_teams_org_name" json:"organization_id"`
	Name           string    `gorm:"not null;uniqueIndex:idx_teams_org_name" json:"name"`
	SCIMExternalID string    `gorm:"type:varchar(255)" json:"scim_external_id,omitempty"`
	Description    string    `gorm:"type:text;default:''" json:"description"`
	CreatedAt      time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName specifies the table name for Team.
func (Team) TableName() string {
	return "teams"
}

// TeamMember links an end user (currently an application-scoped user row; the org-level
// identity migration canonicalises these rows) to a team.
type TeamMember struct {
	TeamID  uuid.UUID `gorm:"type:uuid;primaryKey" json:"team_id"`
	UserID  uuid.UUID `gorm:"type:uuid;primaryKey;index" json:"user_id"`
	AddedAt time.Time `gorm:"autoCreateTime" json:"added_at"`
}

// TableName specifies the table name for TeamMember.
func (TeamMember) TableName() string {
	return "team_members"
}

// TeamRole grants an application role to every member of a team.
type TeamRole struct {
	TeamID     uuid.UUID `gorm:"type:uuid;primaryKey" json:"team_id"`
	AppID      uuid.UUID `gorm:"type:uuid;primaryKey;index" json:"app_id"`
	RoleID     uuid.UUID `gorm:"type:uuid;primaryKey;index" json:"role_id"`
	AssignedAt time.Time `gorm:"autoCreateTime" json:"assigned_at"`
}

// TableName specifies the table name for TeamRole.
func (TeamRole) TableName() string {
	return "team_roles"
}
