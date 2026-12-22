// Package ingest receives bounce and complaint reports from email providers and turns
// them into suppressions. Each provider has an adapter that verifies its own webhook
// (SNS signature, SendGrid ECDSA signature, Postmark basic auth), parses the payload
// into neutral events, and the handler applies the classification rules once:
//
//   - hard bounce, complaint            -> permanent suppression
//   - soft bounce                       -> suppression after N events in a window (expires)
//   - dropped / blocked                 -> recorded for manual review, never suppressed
//
// Every event is stored (deduplicated per provider), and every automatic suppression
// writes an EMAIL_SUPPRESSED activity-log entry naming the provider and the event.
package ingest

import (
	"errors"
	"net/http"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
)

// Classification defaults, overridable per application in the GUI.
const (
	DefaultSoftBounceThreshold = 3
	DefaultSoftBounceWindow    = 24 * time.Hour
	DefaultSoftBounceExpiry    = 30 * 24 * time.Hour
)

var (
	// ErrUnauthorized means the signature or credentials did not verify.
	ErrUnauthorized = errors.New("webhook authentication failed")
	// ErrMalformed means the payload could not be parsed.
	ErrMalformed = errors.New("malformed webhook payload")
	// ErrNotConfigured means the application has no credentials for that provider.
	ErrNotConfigured = errors.New("provider is not configured for this application")
	// ErrUnsupportedProvider means the provider path segment is unknown.
	ErrUnsupportedProvider = errors.New("unsupported email provider")
)

// EventKind is the neutral classification of a provider report.
type EventKind string

const (
	KindHardBounce EventKind = "hard_bounce"
	KindSoftBounce EventKind = "soft_bounce"
	KindComplaint  EventKind = "complaint"
	KindDropped    EventKind = "dropped"
)

// Event is one recipient-level report parsed by an adapter.
type Event struct {
	Kind       EventKind
	Email      string
	EventID    string
	MessageID  string
	OccurredAt time.Time
}

// Config is the per-application ingestion configuration used by the adapters.
type Config struct {
	SESTopicARN         string
	SendGridKey         string // base64-encoded SubjectPublicKeyInfo (ECDSA P-256)
	PostmarkTokenHash   string // bcrypt hash of the basic-auth password
	SoftBounceThreshold int
	SoftBounceWindow    time.Duration
	SoftBounceExpiry    time.Duration
	Now                 time.Time
}

// ConfigFromApp reads the configuration from an application and applies the defaults
// for unset policy values.
func ConfigFromApp(app *models.Application, now time.Time) Config {
	cfg := Config{
		SESTopicARN:         app.EmailIngestSESTopicARN,
		SendGridKey:         app.EmailIngestSendGridKey,
		PostmarkTokenHash:   app.EmailIngestPostmarkTokenHash,
		SoftBounceThreshold: app.EmailSoftBounceThreshold,
		SoftBounceWindow:    time.Duration(app.EmailSoftBounceWindowHours) * time.Hour,
		SoftBounceExpiry:    time.Duration(app.EmailSoftBounceExpiryDays) * 24 * time.Hour,
		Now:                 now,
	}
	return cfg.normalized()
}

func (c Config) normalized() Config {
	if c.SoftBounceThreshold <= 0 {
		c.SoftBounceThreshold = DefaultSoftBounceThreshold
	}
	if c.SoftBounceWindow <= 0 {
		c.SoftBounceWindow = DefaultSoftBounceWindow
	}
	if c.SoftBounceExpiry <= 0 {
		c.SoftBounceExpiry = DefaultSoftBounceExpiry
	}
	if c.Now.IsZero() {
		c.Now = time.Now().UTC()
	}
	return c
}

// Adapter verifies and parses one provider's webhook.
type Adapter interface {
	Name() string
	Parse(req *http.Request, body []byte, cfg Config) ([]Event, error)
}
