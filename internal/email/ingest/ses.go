package ingest

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1" // #nosec G505 -- AWS SNS SignatureVersion 1 is defined as RSA-SHA1; version 2 uses SHA-256.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SESAdapter verifies Amazon SNS notifications (SES bounce and complaint events).
//
// Verification follows the SNS message-signature scheme: the canonical string depends on
// the message type, the signature is RSA PKCS#1 v1.5 over it (SHA-1 for SignatureVersion
// 1, SHA-256 for version 2), and the certificate is fetched from SigningCertURL, which
// must be an AWS SNS host. The application's configured topic ARN must equal TopicArn,
// so a notification from another topic in the same account is rejected.
type SESAdapter struct {
	// FetchCert optionally replaces the certificate download (tests inject a PEM).
	FetchCert func(certURL string) ([]byte, error)
	// ConfirmSubscription optionally replaces the auto-confirmation of a new subscription.
	ConfirmSubscription func(subscribeURL string) error
}

// Name returns the provider path segment.
func (SESAdapter) Name() string { return "ses" }

type snsEnvelope struct {
	Type             string `json:"Type"`
	MessageID        string `json:"MessageId"`
	TopicArn         string `json:"TopicArn"`
	Subject          string `json:"Subject"`
	Message          string `json:"Message"`
	Timestamp        string `json:"Timestamp"`
	SignatureVersion string `json:"SignatureVersion"`
	Signature        string `json:"Signature"`
	SigningCertURL   string `json:"SigningCertURL"`
	SubscribeURL     string `json:"SubscribeURL"`
	Token            string `json:"Token"`
}

// Parse verifies the SNS signature and topic, then maps the SES notification.
func (a SESAdapter) Parse(req *http.Request, body []byte, cfg Config) ([]Event, error) {
	if strings.TrimSpace(cfg.SESTopicARN) == "" {
		return nil, fmt.Errorf("%w: no SES topic ARN", ErrNotConfigured)
	}

	var envelope snsEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: SNS envelope is not JSON", ErrMalformed)
	}
	if envelope.TopicArn != cfg.SESTopicARN {
		return nil, fmt.Errorf("%w: SNS topic does not match the configured topic", ErrUnauthorized)
	}
	if envelope.Signature == "" || envelope.SigningCertURL == "" || envelope.SignatureVersion == "" {
		return nil, fmt.Errorf("%w: SNS signature fields are missing", ErrUnauthorized)
	}

	certPEM, err := a.certificate(envelope.SigningCertURL)
	if err != nil {
		return nil, fmt.Errorf("%w: SNS certificate: %v", ErrUnauthorized, err)
	}
	if err := verifySNSSignature(&envelope, certPEM); err != nil {
		return nil, err
	}

	switch envelope.Type {
	case "SubscriptionConfirmation", "UnsubscribeConfirmation":
		if envelope.SubscribeURL != "" {
			confirm := a.ConfirmSubscription
			if confirm == nil {
				confirm = confirmSNSSubscription
			}
			if err := confirm(envelope.SubscribeURL); err != nil {
				return nil, fmt.Errorf("%w: SNS subscription confirmation failed: %v", ErrUnauthorized, err)
			}
		}
		return nil, nil
	case "Notification":
		return parseSESNotification(envelope, cfg.Now)
	default:
		return nil, nil
	}
}

func (a SESAdapter) certificate(certURL string) ([]byte, error) {
	if a.FetchCert != nil {
		return a.FetchCert(certURL)
	}
	if err := validateSNSHost(certURL); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(certURL)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("certificate download returned %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 1<<20))
}

func verifySNSSignature(envelope *snsEnvelope, certPEM []byte) error {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return fmt.Errorf("%w: SNS certificate is not PEM", ErrUnauthorized)
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("%w: SNS certificate is not parseable", ErrUnauthorized)
	}
	publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
	if !ok {
		return fmt.Errorf("%w: SNS certificate is not RSA", ErrUnauthorized)
	}

	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil {
		return fmt.Errorf("%w: SNS signature is not base64", ErrUnauthorized)
	}

	canonical := snsCanonicalString(envelope)
	switch envelope.SignatureVersion {
	case "1":
		digest := sha1.Sum([]byte(canonical)) // #nosec G401,G505 -- required by SNS SignatureVersion 1; version 2 uses SHA-256 below.
		if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA1, digest[:], signature); err != nil {
			return fmt.Errorf("%w: SNS signature does not verify", ErrUnauthorized)
		}
	case "2":
		digest := sha256.Sum256([]byte(canonical))
		if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature); err != nil {
			return fmt.Errorf("%w: SNS signature does not verify", ErrUnauthorized)
		}
	default:
		return fmt.Errorf("%w: unsupported SNS signature version %q", ErrUnauthorized, envelope.SignatureVersion)
	}
	return nil
}

// snsCanonicalString builds the string SNS signs. Notification and subscription messages
// have different field sets; the order is fixed by the SNS specification.
func snsCanonicalString(envelope *snsEnvelope) string {
	if envelope.Type == "Notification" {
		return "Message\n" + envelope.Message +
			"\nMessageId\n" + envelope.MessageID +
			"\nTimestamp\n" + envelope.Timestamp
	}
	return "Message\n" + envelope.Message +
		"\nMessageId\n" + envelope.MessageID +
		"\nSubscribeURL\n" + envelope.SubscribeURL +
		"\nTimestamp\n" + envelope.Timestamp +
		"\nToken\n" + envelope.Token +
		"\nTopicArn\n" + envelope.TopicArn +
		"\nType\n" + envelope.Type
}

func validateSNSHost(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid SNS URL: %w", err)
	}
	if parsed.Scheme != "https" {
		return fmt.Errorf("SNS URL must use https")
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasPrefix(host, "sns.") ||
		(!strings.HasSuffix(host, ".amazonaws.com") && !strings.HasSuffix(host, ".amazonaws.com.cn")) {
		return fmt.Errorf("host %q is not an AWS SNS host", host)
	}
	return nil
}

func confirmSNSSubscription(subscribeURL string) error {
	if err := validateSNSHost(subscribeURL); err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(subscribeURL)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("subscription confirmation returned %d", response.StatusCode)
	}
	return nil
}

func parseSESNotification(envelope snsEnvelope, now time.Time) ([]Event, error) {
	var notification struct {
		NotificationType string `json:"notificationType"`
		Bounce           struct {
			BounceType        string `json:"bounceType"`
			BouncedRecipients []struct {
				EmailAddress string `json:"emailAddress"`
			} `json:"bouncedRecipients"`
		} `json:"bounce"`
		Complaint struct {
			ComplainedRecipients []struct {
				EmailAddress string `json:"emailAddress"`
			} `json:"complainedRecipients"`
		} `json:"complaint"`
		Mail struct {
			MessageID string `json:"messageId"`
		} `json:"mail"`
	}
	if err := json.Unmarshal([]byte(envelope.Message), &notification); err != nil {
		return nil, fmt.Errorf("%w: SES notification message is not JSON", ErrMalformed)
	}

	occurredAt := now
	if parsed, err := time.Parse(time.RFC3339, envelope.Timestamp); err == nil {
		occurredAt = parsed.UTC()
	}

	events := make([]Event, 0)
	switch notification.NotificationType {
	case "Bounce":
		kind := KindSoftBounce
		switch notification.Bounce.BounceType {
		case "Permanent":
			kind = KindHardBounce
		case "Transient":
			kind = KindSoftBounce
		}
		for _, recipient := range notification.Bounce.BouncedRecipients {
			if strings.TrimSpace(recipient.EmailAddress) == "" {
				continue
			}
			events = append(events, Event{
				Kind:       kind,
				Email:      recipient.EmailAddress,
				EventID:    envelope.MessageID + "|" + recipient.EmailAddress,
				MessageID:  notification.Mail.MessageID,
				OccurredAt: occurredAt,
			})
		}
	case "Complaint":
		for _, recipient := range notification.Complaint.ComplainedRecipients {
			if strings.TrimSpace(recipient.EmailAddress) == "" {
				continue
			}
			events = append(events, Event{
				Kind:       KindComplaint,
				Email:      recipient.EmailAddress,
				EventID:    envelope.MessageID + "|" + recipient.EmailAddress,
				MessageID:  notification.Mail.MessageID,
				OccurredAt: occurredAt,
			})
		}
	}

	return events, nil
}
