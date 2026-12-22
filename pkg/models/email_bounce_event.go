package models

import (
	"time"

	"github.com/google/uuid"
)

// Email bounce event kinds. They match the suppression reasons for the events that
// suppress immediately, plus "dropped" for provider events that are recorded for manual
// review but never suppress on their own.
const (
	BounceEventHardBounce = "hard_bounce"
	BounceEventSoftBounce = "soft_bounce"
	BounceEventComplaint  = "complaint"
	BounceEventDropped    = "dropped"
)

// EmailBounceEvent is one bounce, complaint or drop report received from a provider
// webhook. Soft bounces are counted over a window to decide when to suppress; every
// event is kept for the audit trail (the dedupe key makes webhook retries idempotent).
type EmailBounceEvent struct {
	ID         uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AppID      uuid.UUID `gorm:"type:uuid;not null;index:idx_bounce_app_email_time" json:"app_id"`
	Email      string    `gorm:"type:varchar(255);not null;index:idx_bounce_app_email_time" json:"email"`
	Provider   string    `gorm:"type:varchar(30);not null;uniqueIndex:idx_bounce_dedupe" json:"provider"`
	EventKey   string    `gorm:"type:varchar(255);not null;uniqueIndex:idx_bounce_dedupe" json:"event_key"`
	EventType  string    `gorm:"type:varchar(20);not null" json:"event_type"`
	MessageID  string    `gorm:"type:varchar(255);default:''" json:"message_id,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
	CreatedAt  time.Time `gorm:"autoCreateTime;index:idx_bounce_app_email_time" json:"created_at"`
}

// TableName specifies the table name for EmailBounceEvent.
func (EmailBounceEvent) TableName() string {
	return "email_bounce_events"
}
