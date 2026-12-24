package models

import (
	"time"

	"github.com/google/uuid"
)

// DefaultOrganizationID is the well-known organisation created for the default tenant and
// used when a tenant is created without an explicit organisation. It matches the default
// tenant and application ids so a migrated install keeps a predictable default.
const DefaultOrganizationID = "00000000-0000-0000-0000-000000000001"

// Organization is the top-level tenancy and administration boundary (v2.0). A tenant
// belongs to exactly one organisation; organisations own tenants, teams and (from the
// v2 identity change) end-user identities.
type Organization struct {
	ID          uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	Name        string    `gorm:"not null" json:"name"`
	Description string    `gorm:"not null;default:''" json:"description"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides the default table name.
func (Organization) TableName() string {
	return "organizations"
}
