package models

import (
	"time"

	"github.com/google/uuid"
)

// EmailSuppression reasons. Hard bounces and complaints are permanent; soft bounces
// are recorded with an expiry so a transient mailbox problem does not silence an
// address forever; manual entries come from an operator.
const (
	SuppressionReasonHardBounce = "hard_bounce"
	SuppressionReasonSoftBounce = "soft_bounce"
	SuppressionReasonComplaint  = "complaint"
	SuppressionReasonManual     = "manual"
)

// EmailSuppression records an address that must not receive mail from an application.
// The API stops sending to it before the SMTP call, which protects the sender
// reputation the same way provider-side suppression lists do.
type EmailSuppression struct {
	ID        uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AppID     uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_suppression_app_email" json:"app_id"`
	Email     string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_suppression_app_email" json:"email"`
	Reason    string     `gorm:"type:varchar(20);not null" json:"reason"`
	Source    string     `gorm:"type:varchar(60);not null;default:'manual'" json:"source"`
	Note      string     `gorm:"type:text" json:"note,omitempty"`
	CreatedAt time.Time  `gorm:"autoCreateTime" json:"created_at"`
	ExpiresAt *time.Time `gorm:"index" json:"expires_at,omitempty"`
}

// TableName specifies the table name for EmailSuppression.
func (EmailSuppression) TableName() string {
	return "email_suppressions"
}
