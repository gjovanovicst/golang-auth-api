package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// AdminAccount represents a system-level admin user for the Admin GUI.
// These are separate from regular User accounts — admin accounts are not
// scoped to any application and have full system access.
type AdminAccount struct {
	ID           uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	Username     string     `gorm:"uniqueIndex;not null" json:"username"`
	Email        string     `gorm:"uniqueIndex" json:"email"`
	PasswordHash string     `gorm:"not null" json:"-"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	// IsSuperAdmin marks an admin with access to every organisation. Existing admin
	// accounts become super-admins in v2.0; org-scoped admins will be created with false
	// and an AdminOrgMembership row.
	IsSuperAdmin bool `gorm:"not null;default:true" json:"is_super_admin"`

	// Two-Factor Authentication fields
	TwoFAEnabled       bool           `gorm:"default:false" json:"two_fa_enabled"`
	TwoFAMethod        string         `gorm:"type:varchar(20)" json:"two_fa_method"`
	TwoFASecret        string         `gorm:"type:text" json:"-"`
	TwoFARecoveryCodes datatypes.JSON `gorm:"type:jsonb" json:"-"`

	// Magic Link authentication
	MagicLinkEnabled bool `gorm:"default:false" json:"magic_link_enabled"`

	// Backup email for 2FA recovery (separate from primary admin email)
	BackupEmail         string `gorm:"type:varchar(255);default:''" json:"backup_email,omitempty"`
	BackupEmailVerified bool   `gorm:"default:false" json:"backup_email_verified"`
}

// TableName overrides the default table name
func (AdminAccount) TableName() string {
	return "admin_accounts"
}
