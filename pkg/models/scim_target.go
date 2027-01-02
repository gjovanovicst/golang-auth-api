package models

import (
	"time"

	"github.com/google/uuid"
)

// Scopes of an outbound SCIM target.
const (
	SCIMTargetScopeApplication  = "application"
	SCIMTargetScopeOrganization = "organization"
)

// SCIMTarget is an external SCIM 2.0 server that receives users and teams of one organisation.
// The bearer credential is stored encrypted and is never part of a response.
type SCIMTarget struct {
	ID                   uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID       uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex:idx_scim_targets_org_name,priority:1" json:"organization_id"`
	Name                 string     `gorm:"type:varchar(100);not null;uniqueIndex:idx_scim_targets_org_name,priority:2,expression:lower(name)" json:"name"`
	BaseURL              string     `gorm:"type:text;not null" json:"base_url"`
	CredentialEnc        []byte     `gorm:"type:bytea;not null" json:"-"`
	CredentialKeyVersion int16      `gorm:"type:smallint;not null" json:"-"`
	Scope                string     `gorm:"type:varchar(20);not null" json:"scope"`
	ApplicationID        *uuid.UUID `gorm:"type:uuid;index" json:"application_id,omitempty"` // Set only for the application scope
	DeleteOnRemoval      bool       `gorm:"not null;default:false" json:"delete_on_removal"`
	Enabled              bool       `gorm:"not null;default:false" json:"enabled"`
	CreatedBy            string     `gorm:"type:varchar(255);not null;default:''" json:"created_by"`
	CreatedAt            time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	Organization *Organization    `gorm:"foreignKey:OrganizationID;constraint:OnDelete:CASCADE" json:"-"`
	Application  *Application     `gorm:"foreignKey:ApplicationID;constraint:OnDelete:CASCADE" json:"-"`
	Teams        []SCIMTargetTeam `gorm:"foreignKey:TargetID;constraint:OnDelete:CASCADE" json:"-"`
}

// TableName specifies the table name for SCIMTarget.
func (SCIMTarget) TableName() string {
	return "scim_targets"
}

// SCIMTargetTeam selects a team that a target receives as a SCIM group.
type SCIMTargetTeam struct {
	TargetID  uuid.UUID `gorm:"type:uuid;primaryKey" json:"target_id"`
	TeamID    uuid.UUID `gorm:"type:uuid;primaryKey;index" json:"team_id"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`

	Team *Team `gorm:"foreignKey:TeamID;constraint:OnDelete:CASCADE" json:"-"`
}

// TableName specifies the table name for SCIMTargetTeam.
func (SCIMTargetTeam) TableName() string {
	return "scim_target_teams"
}
