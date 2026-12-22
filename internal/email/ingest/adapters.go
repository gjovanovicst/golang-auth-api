package ingest

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	sendGridSignatureHeader = "X-Twilio-Email-Event-Webhook-Signature"
	sendGridTimestampHeader = "X-Twilio-Email-Event-Webhook-Timestamp"
	// sendGridClockWindow rejects replays of an old signed payload.
	sendGridClockWindow = 10 * time.Minute
)

// SendGridAdapter verifies SendGrid Event Webhook requests.
//
// Signature: ECDSA P-256/SHA-256 over (timestamp + raw body), sent as
// X-Twilio-Email-Event-Webhook-Signature (base64 DER) with the timestamp in
// X-Twilio-Email-Event-Webhook-Timestamp. The public key is the one SendGrid shows in
// Settings → Mail Settings → Event Webhook, base64-encoded SubjectPublicKeyInfo, and is
// configured per application in the GUI.
type SendGridAdapter struct{}

// Name returns the provider path segment.
func (SendGridAdapter) Name() string { return "sendgrid" }

// Parse verifies the signature and maps bounce/deferred/spamreport/dropped events.
func (SendGridAdapter) Parse(req *http.Request, body []byte, cfg Config) ([]Event, error) {
	key := strings.TrimSpace(cfg.SendGridKey)
	if key == "" {
		return nil, fmt.Errorf("%w: no SendGrid verification key", ErrNotConfigured)
	}

	timestamp := req.Header.Get(sendGridTimestampHeader)
	signature := req.Header.Get(sendGridSignatureHeader)
	if timestamp == "" || signature == "" {
		return nil, fmt.Errorf("%w: missing SendGrid signature headers", ErrUnauthorized)
	}

	publicKey, err := parseSendGridVerificationKey(key)
	if err != nil {
		return nil, err
	}

	signatureBytes, err := decodeBase64(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: signature is not base64", ErrUnauthorized)
	}
	digest := sha256.Sum256(append([]byte(timestamp), body...))
	if !ecdsa.VerifyASN1(publicKey, digest[:], signatureBytes) {
		return nil, fmt.Errorf("%w: SendGrid signature does not verify", ErrUnauthorized)
	}

	if ts, parseErr := strconv.ParseInt(timestamp, 10, 64); parseErr == nil {
		delta := cfg.Now.Sub(time.Unix(ts, 0))
		if delta > sendGridClockWindow || delta < -sendGridClockWindow {
			return nil, fmt.Errorf("%w: SendGrid timestamp is outside the accepted window", ErrUnauthorized)
		}
	}

	var payload []struct {
		Event       string `json:"event"`
		Email       string `json:"email"`
		SGEventID   string `json:"sg_event_id"`
		SGMessageID string `json:"sg_message_id"`
		Timestamp   int64  `json:"timestamp"`
		Reason      string `json:"reason"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: SendGrid body is not a JSON array of events", ErrMalformed)
	}

	events := make([]Event, 0, len(payload))
	for _, item := range payload {
		var kind EventKind
		switch strings.ToLower(item.Event) {
		case "bounce":
			kind = KindHardBounce
		case "deferred":
			kind = KindSoftBounce
		case "spamreport":
			kind = KindComplaint
		case "dropped":
			kind = KindDropped
		default:
			// delivered, open, click, unsubscribe, group_unsubscribe, …
			continue
		}
		if strings.TrimSpace(item.Email) == "" {
			continue
		}

		eventKey := strings.TrimSpace(item.SGEventID)
		if eventKey == "" {
			eventKey = fmt.Sprintf("%s|%d|%s", item.Email, item.Timestamp, item.Event)
		}
		occurredAt := cfg.Now
		if item.Timestamp > 0 {
			occurredAt = time.Unix(item.Timestamp, 0).UTC()
		}

		events = append(events, Event{
			Kind:       kind,
			Email:      item.Email,
			EventID:    eventKey,
			MessageID:  item.SGMessageID,
			OccurredAt: occurredAt,
		})
	}

	return events, nil
}

func parseSendGridVerificationKey(encoded string) (*ecdsa.PublicKey, error) {
	raw, err := decodeBase64(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: SendGrid verification key is not base64", ErrNotConfigured)
	}
	parsed, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: SendGrid verification key is not a public key", ErrNotConfigured)
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%w: SendGrid verification key is not ECDSA", ErrNotConfigured)
	}
	return key, nil
}

func decodeBase64(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if raw, err := base64.StdEncoding.DecodeString(value); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(value)
}

// PostmarkAdapter verifies Postmark webhook requests.
//
// Postmark sends HTTP Basic auth from the webhook URL; the username is expected to be
// "postmark" and the password is compared against the bcrypt hash stored for the
// application (the token is written once in the GUI and never stored in plaintext).
type PostmarkAdapter struct{}

// Name returns the provider path segment.
func (PostmarkAdapter) Name() string { return "postmark" }

// Parse verifies the basic-auth credentials and maps bounce/complaint records.
func (PostmarkAdapter) Parse(req *http.Request, body []byte, cfg Config) ([]Event, error) {
	if strings.TrimSpace(cfg.PostmarkTokenHash) == "" {
		return nil, fmt.Errorf("%w: no Postmark webhook token", ErrNotConfigured)
	}

	username, password, ok := req.BasicAuth()
	if !ok || username != "postmark" {
		return nil, fmt.Errorf("%w: missing or unexpected Postmark basic-auth username", ErrUnauthorized)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(cfg.PostmarkTokenHash), []byte(password)); err != nil {
		return nil, fmt.Errorf("%w: Postmark webhook token does not match", ErrUnauthorized)
	}

	var payload struct {
		RecordType string `json:"RecordType"`
		Type       string `json:"Type"`
		Email      string `json:"Email"`
		MessageID  string `json:"MessageID"`
		ID         string `json:"ID"`
		BouncedAt  string `json:"BouncedAt"`
		ReceivedAt string `json:"ReceivedAt"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: Postmark body is not JSON", ErrMalformed)
	}

	var kind EventKind
	switch payload.RecordType {
	case "Bounce":
		switch payload.Type {
		case "HardBounce":
			kind = KindHardBounce
		case "SoftBounce", "Transient":
			kind = KindSoftBounce
		case "Blocked", "DMARC":
			kind = KindDropped
		default:
			kind = KindSoftBounce
		}
	case "SpamComplaint":
		kind = KindComplaint
	default:
		// Delivery and subscription-change records are not failures.
		return nil, nil
	}

	occurredAt := cfg.Now
	for _, raw := range []string{payload.BouncedAt, payload.ReceivedAt} {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			occurredAt = parsed.UTC()
			break
		}
	}

	eventKey := strings.TrimSpace(payload.ID)
	if eventKey == "" {
		eventKey = fmt.Sprintf("%s|%s|%s", payload.MessageID, payload.Email, payload.Type)
	}

	if strings.TrimSpace(payload.Email) == "" {
		return nil, nil
	}

	return []Event{{
		Kind:       kind,
		Email:      payload.Email,
		EventID:    eventKey,
		MessageID:  payload.MessageID,
		OccurredAt: occurredAt,
	}}, nil
}
