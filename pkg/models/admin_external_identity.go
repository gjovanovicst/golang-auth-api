package models

import (
	"time"

	"github.com/google/uuid"
)

// AdminExternalIdentity links an existing AdminAccount to one organisation SSO provider by
// the provider's immutable subject. Email is retained for display/audit only and never
// participates in login resolution. A provider/admin pair can have at most one link.
type AdminExternalIdentity struct {
	ID          uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AdminID     uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_admin_external_provider_admin" json:"admin_id"`
	ProviderID  uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_admin_external_provider_subject;uniqueIndex:idx_admin_external_provider_admin" json:"provider_id"`
	Subject     string     `gorm:"type:text;not null;uniqueIndex:idx_admin_external_provider_subject" json:"subject"`
	Email       string     `gorm:"type:varchar(320);not null;default:''" json:"email,omitempty"`
	Enabled     bool       `gorm:"not null;default:true" json:"enabled"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides GORM's default table name.
func (AdminExternalIdentity) TableName() string { return "admin_external_identities" }
