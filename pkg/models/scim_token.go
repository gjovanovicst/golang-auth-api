package models

import (
	"time"

	"github.com/google/uuid"
)

// SCIMToken is an organisation-scoped SCIM 2.0 bearer credential. Only the SHA-256 hash
// of the token is stored; the plaintext is shown once at creation/rotation.
type SCIMToken struct {
	ID             uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID uuid.UUID  `gorm:"type:uuid;not null;index" json:"organization_id"`
	Label          string     `gorm:"type:varchar(255);not null" json:"label"`
	TokenHash      string     `gorm:"type:varchar(64);not null;uniqueIndex" json:"-"`
	TokenPrefix    string     `gorm:"type:varchar(16);not null;default:''" json:"token_prefix"` // #nosec G101 -- display prefix, not a credential
	CreatedBy      string     `gorm:"type:varchar(255);not null;default:''" json:"created_by"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName specifies the table name for SCIMToken.
func (SCIMToken) TableName() string {
	return "scim_tokens"
}
