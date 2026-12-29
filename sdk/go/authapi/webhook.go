package authapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// WebhookSignatureHeader is the header carrying "sha256=<hex>" on webhook deliveries.
	WebhookSignatureHeader = "X-Webhook-Signature"
	// WebhookSignaturePrefix is the algorithm prefix used by the server.
	WebhookSignaturePrefix = "sha256="
)

// SignWebhookPayload returns the signature value for payload using secret, in the same
// format the server sends in X-Webhook-Signature ("sha256=<hex>").
func SignWebhookPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return WebhookSignaturePrefix + hex.EncodeToString(mac.Sum(nil))
}

// VerifyWebhookSignature checks X-Webhook-Signature against the raw request body in
// constant time. The prefix must be "sha256="; the digest hex may be upper or lower case.
// Always pass the raw bytes before JSON parsing.
func VerifyWebhookSignature(secret string, payload []byte, signature string) bool {
	if secret == "" || !strings.HasPrefix(signature, WebhookSignaturePrefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(signature, WebhookSignaturePrefix))
	if err != nil || len(got) != sha256.Size {
		return false
	}
	expected := hmac.New(sha256.New, []byte(secret))
	_, _ = expected.Write(payload)
	return hmac.Equal(got, expected.Sum(nil))
}
