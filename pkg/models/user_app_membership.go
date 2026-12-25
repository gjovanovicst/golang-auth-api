package models

import (
	"time"

	"github.com/google/uuid"
)

// UserAppMembership grants an organisation user direct access to one application.
// Access can also be inherited from a team role grant; both are materialised as rows so
// the current application-scoped authorisation code can resolve membership.
type UserAppMembership struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey" json:"user_id"`
	AppID     uuid.UUID `gorm:"type:uuid;primaryKey;index" json:"app_id"`
	Source    string    `gorm:"type:varchar(20);not null;default:'registration'" json:"source"` // registration, admin, invitation
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}

// TableName specifies the table name for UserAppMembership.
func (UserAppMembership) TableName() string {
	return "user_app_memberships"
}

// UserAlias maps a user row that was merged away during the org-level identity
// migration to its canonical user. Used for history/support, tokens and external ids.
type UserAlias struct {
	OldUserID       uuid.UUID `gorm:"type:uuid;primaryKey" json:"old_user_id"`
	OrganizationID  uuid.UUID `gorm:"type:uuid;not null;index" json:"organization_id"`
	CanonicalUserID uuid.UUID `gorm:"type:uuid;not null;index" json:"canonical_user_id"`
	MergedAt        time.Time `gorm:"autoCreateTime" json:"merged_at"`
}

// TableName specifies the table name for UserAlias.
func (UserAlias) TableName() string {
	return "user_aliases"
}
