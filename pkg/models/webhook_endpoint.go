package models

import (
	"time"

	"github.com/google/uuid"
)

// WebhookEndpoint represents a registered webhook URL for a specific application and event type.
// One endpoint per (AppID, EventType) composite — explicit and simple model.
// The signing secret is stored as an HMAC-SHA256 key and shown only once at creation time.
type WebhookEndpoint struct {
	ID        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AppID     uuid.UUID `gorm:"type:uuid;not null;index:idx_webhook_app_event,unique,composite:app_event" json:"app_id"`
	EventType string    `gorm:"not null;index:idx_webhook_app_event,unique,composite:app_event" json:"event_type"`
	URL       string    `gorm:"not null" json:"url"`
	// Secret is the legacy plaintext signing key. It is emptied as soon as the row is
	// migrated to SecretEnc and must never be written again.
	Secret string `gorm:"not null" json:"-"`
	// SecretEnc is the AES-256-GCM ciphertext of the signing key (nonce||ciphertext).
	// The plaintext is shown once, at creation or rotation time, and never read back.
	SecretEnc []byte `gorm:"column:secret_enc" json:"-"`
	// SecretKeyVersion is the key version that produced SecretEnc.
	SecretKeyVersion int16 `gorm:"column:secret_key_version;not null;default:0" json:"-"`
	// Retry policy: how many attempts, how long each may take, and how the delay grows.
	MaxAttempts           int        `gorm:"column:max_attempts;not null;default:5" json:"max_attempts"`
	RequestTimeoutSeconds int        `gorm:"column:request_timeout_seconds;not null;default:10" json:"request_timeout_seconds"`
	Backoff               string     `gorm:"column:backoff;type:varchar(20);not null;default:'exponential'" json:"backoff"`
	RetryDisabled         bool       `gorm:"column:retry_disabled;not null;default:false" json:"retry_disabled"`
	IsActive              bool       `gorm:"not null;default:true" json:"is_active"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	DeletedAt             *time.Time `gorm:"index" json:"-"`
}

// TableName specifies the table name for WebhookEndpoint
func (WebhookEndpoint) TableName() string {
	return "webhook_endpoints"
}

// ValidEventTypes returns the list of supported webhook event types.
var ValidEventTypes = []string{
	"user.registered",
	"user.verified",
	"user.login",
	"user.password_changed",
	"user.membership_added",
	"user.membership_removed",
	"user.deleted",
	"2fa.enabled",
	"2fa.disabled",
	"social.linked",
	"social.unlinked",
}
