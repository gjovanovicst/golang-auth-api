package models

import (
	"time"

	"github.com/google/uuid"
)

// AdminOrgMembership scopes an AdminAccount to an organisation. Super-admins (see
// AdminAccount.IsSuperAdmin) do not need a membership; org admins get "admin" (manage
// resources) or "owner" (also manage the organisation's admins) on one or more orgs.
type AdminOrgMembership struct {
	AdminID        uuid.UUID `gorm:"type:uuid;not null;primaryKey" json:"admin_id"`
	OrganizationID uuid.UUID `gorm:"type:uuid;not null;primaryKey;index:idx_admin_org_memberships_organization" json:"organization_id"`
	Role           string    `gorm:"type:varchar(20);not null;default:'admin'" json:"role"`
	CreatedAt      time.Time `gorm:"autoCreateTime" json:"created_at"`
}

// TableName overrides the default table name.
func (AdminOrgMembership) TableName() string {
	return "admin_org_memberships"
}
