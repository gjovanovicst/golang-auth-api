package ingest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ─── SendGrid ──────────────────────────────────────────────────────────────────

func sendGridTestSetup(t *testing.T) (*ecdsa.PrivateKey, Config) {
	t.Helper()
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	return privateKey, Config{SendGridKey: base64.StdEncoding.EncodeToString(der), Now: time.Now().UTC()}
}

func sendGridRequest(t *testing.T, privateKey *ecdsa.PrivateKey, body []byte, timestamp string) *http.Request {
	t.Helper()
	digest := sha256.Sum256(append([]byte(timestamp), body...))
	signature, err := ecdsa.SignASN1(rand.Reader, privateKey, digest[:])
	if err != nil {
		t.Fatalf("sign SendGrid payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/email/sendgrid/app", nil)
	req.Header.Set(sendGridSignatureHeader, base64.StdEncoding.EncodeToString(signature))
	req.Header.Set(sendGridTimestampHeader, timestamp)
	return req
}

func TestSendGridAdapterParsesRecordedPayload(t *testing.T) {
	privateKey, cfg := sendGridTestSetup(t)
	now := time.Now().Unix()
	body := []byte(`[
		{"email":"hard@example.com","event":"bounce","sg_event_id":"evt-1","sg_message_id":"msg-1","timestamp":` + parseInt(now) + `,"reason":"550 mailbox unavailable"},
		{"email":"soft@example.com","event":"deferred","sg_event_id":"evt-2","sg_message_id":"msg-2","timestamp":` + parseInt(now) + `},
		{"email":"complaint@example.com","event":"spamreport","sg_event_id":"evt-3","sg_message_id":"msg-3","timestamp":` + parseInt(now) + `},
		{"email":"drop@example.com","event":"dropped","sg_event_id":"evt-4","sg_message_id":"msg-4","timestamp":` + parseInt(now) + `},
		{"email":"ok@example.com","event":"delivered","sg_event_id":"evt-5","sg_message_id":"msg-5","timestamp":` + parseInt(now) + `},
		{"email":"ok@example.com","event":"open","sg_event_id":"evt-6","sg_message_id":"msg-6","timestamp":` + parseInt(now) + `}
	]`)

	req := sendGridRequest(t, privateKey, body, parseInt(now))
	events, err := SendGridAdapter{}.Parse(req, body, cfg)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 events (bounce, deferred, spamreport, dropped), got %d: %+v", len(events), events)
	}

	want := []struct {
		email string
		kind  EventKind
		id    string
	}{
		{"hard@example.com", KindHardBounce, "evt-1"},
		{"soft@example.com", KindSoftBounce, "evt-2"},
		{"complaint@example.com", KindComplaint, "evt-3"},
		{"drop@example.com", KindDropped, "evt-4"},
	}
	for i, expected := range want {
		if events[i].Email != expected.email || events[i].Kind != expected.kind || events[i].EventID != expected.id {
			t.Fatalf("event %d: got %+v, want %+v", i, events[i], expected)
		}
	}
}

func TestSendGridAdapterRejectsBadSignatures(t *testing.T) {
	privateKey, cfg := sendGridTestSetup(t)
	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}
	body := []byte(`[{"email":"a@example.com","event":"bounce","sg_event_id":"e1","timestamp":1}]`)
	now := time.Now().Unix()

	// Signature from another key.
	if _, err := (SendGridAdapter{}).Parse(sendGridRequest(t, otherKey, body, parseInt(now)), body, cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong key: got %v, want ErrUnauthorized", err)
	}

	// Signed body altered after signing.
	tampered := []byte(`[{"email":"b@example.com","event":"bounce","sg_event_id":"e1","timestamp":1}]`)
	if _, err := (SendGridAdapter{}).Parse(sendGridRequest(t, privateKey, body, parseInt(now)), tampered, cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("tampered body: got %v, want ErrUnauthorized", err)
	}

	// Old timestamp (replay) is outside the accepted window.
	oldTimestamp := parseInt(now - 3600)
	if _, err := (SendGridAdapter{}).Parse(sendGridRequest(t, privateKey, body, oldTimestamp), body, cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("old timestamp: got %v, want ErrUnauthorized", err)
	}

	// Missing headers.
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	if _, err := (SendGridAdapter{}).Parse(req, body, cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing headers: got %v, want ErrUnauthorized", err)
	}

	// Not configured.
	if _, err := (SendGridAdapter{}).Parse(req, body, Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured: got %v, want ErrNotConfigured", err)
	}

	// Signed, but the payload is not a JSON array.
	garbage := []byte(`{"not":"an array"}`)
	if _, err := (SendGridAdapter{}).Parse(sendGridRequest(t, privateKey, garbage, parseInt(now)), garbage, cfg); !errors.Is(err, ErrMalformed) {
		t.Fatalf("malformed body: got %v, want ErrMalformed", err)
	}
}

// ─── Postmark ──────────────────────────────────────────────────────────────────

func postmarkConfig(t *testing.T, token string) Config {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(token), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash token: %v", err)
	}
	return Config{PostmarkTokenHash: string(hash), Now: time.Now().UTC()}
}

func postmarkRequest(body string, username, password string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/email/postmark/app", strings.NewReader(body))
	req.SetBasicAuth(username, password)
	return req
}

func TestPostmarkAdapterParsesRecordedPayload(t *testing.T) {
	cfg := postmarkConfig(t, "postmark-secret")
	cases := []struct {
		name string
		body string
		kind EventKind
		want int
	}{
		{"hard bounce", `{"RecordType":"Bounce","Type":"HardBounce","Email":"hard@example.com","MessageID":"m1","ID":"1","BouncedAt":"2026-12-20T10:00:00Z"}`, KindHardBounce, 1},
		{"soft bounce", `{"RecordType":"Bounce","Type":"SoftBounce","Email":"soft@example.com","MessageID":"m2","ID":"2"}`, KindSoftBounce, 1},
		{"transient", `{"RecordType":"Bounce","Type":"Transient","Email":"t@example.com","MessageID":"m3","ID":"3"}`, KindSoftBounce, 1},
		{"blocked", `{"RecordType":"Bounce","Type":"Blocked","Email":"blocked@example.com","MessageID":"m4","ID":"4"}`, KindDropped, 1},
		{"complaint", `{"RecordType":"SpamComplaint","Email":"complaint@example.com","MessageID":"m5","ID":"5"}`, KindComplaint, 1},
		{"delivery ignored", `{"RecordType":"Delivery","Email":"ok@example.com","MessageID":"m6","ID":"6"}`, "", 0},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			req := postmarkRequest(testCase.body, "postmark", "postmark-secret")
			events, err := PostmarkAdapter{}.Parse(req, []byte(testCase.body), cfg)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(events) != testCase.want {
				t.Fatalf("expected %d events, got %d", testCase.want, len(events))
			}
			if testCase.want == 1 && events[0].Kind != testCase.kind {
				t.Fatalf("kind: got %q, want %q", events[0].Kind, testCase.kind)
			}
		})
	}
}

func TestPostmarkAdapterRejectsBadCredentials(t *testing.T) {
	cfg := postmarkConfig(t, "postmark-secret")
	body := `{"RecordType":"Bounce","Type":"HardBounce","Email":"a@example.com","ID":"1"}`

	if _, err := (PostmarkAdapter{}).Parse(postmarkRequest(body, "postmark", "wrong-token"), []byte(body), cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong password: got %v, want ErrUnauthorized", err)
	}
	if _, err := (PostmarkAdapter{}).Parse(postmarkRequest(body, "someone", "postmark-secret"), []byte(body), cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong username: got %v, want ErrUnauthorized", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if _, err := (PostmarkAdapter{}).Parse(req, []byte(body), cfg); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing auth: got %v, want ErrUnauthorized", err)
	}
	if _, err := (PostmarkAdapter{}).Parse(req, []byte(body), Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured: got %v, want ErrNotConfigured", err)
	}
	if _, err := (PostmarkAdapter{}).Parse(postmarkRequest("{not json", "postmark", "postmark-secret"), []byte("{not json"), cfg); !errors.Is(err, ErrMalformed) {
		t.Fatalf("malformed: got %v, want ErrMalformed", err)
	}
}

// ─── SES / SNS ─────────────────────────────────────────────────────────────────

type sesFixture struct {
	privateKey *rsa.PrivateKey
	certPEM    []byte
	config     Config
}

func newSESFixture(t *testing.T) *sesFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "sns.amazonaws.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return &sesFixture{
		privateKey: key,
		certPEM:    certPEM,
		config:     Config{SESTopicARN: "arn:aws:sns:eu-central-1:123456789012:auth-bounces", Now: time.Now().UTC()},
	}
}

func (f *sesFixture) signEnvelope(t *testing.T, envelope map[string]any) []byte {
	t.Helper()
	envelope["SignatureVersion"] = "2"
	envelope["SigningCertURL"] = "https://sns.eu-central-1.amazonaws.com/SimpleNotificationService-test.pem"

	canonical := snsCanonicalString(&snsEnvelope{
		Type:         envelope["Type"].(string),
		MessageID:    envelope["MessageId"].(string),
		TopicArn:     envelope["TopicArn"].(string),
		Message:      envelope["Message"].(string),
		Timestamp:    envelope["Timestamp"].(string),
		SubscribeURL: stringValue(envelope["SubscribeURL"]),
		Token:        stringValue(envelope["Token"]),
	})
	digest := sha256.Sum256([]byte(canonical))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign SNS envelope: %v", err)
	}
	envelope["Signature"] = base64.StdEncoding.EncodeToString(signature)
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return raw
}

func (f *sesFixture) adapter() SESAdapter {
	return SESAdapter{FetchCert: func(url string) ([]byte, error) {
		if url != "https://sns.eu-central-1.amazonaws.com/SimpleNotificationService-test.pem" {
			return nil, errors.New("unexpected cert URL")
		}
		return f.certPEM, nil
	}}
}

func TestSESAdapterParsesBounceAndComplaint(t *testing.T) {
	fixture := newSESFixture(t)

	const bounceMessage = `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"hard@example.com"},{"emailAddress":"other@example.com"}]},"mail":{"messageId":"mail-1"}}`
	envelope := map[string]any{
		"Type":      "Notification",
		"MessageId": "sns-1",
		"TopicArn":  fixture.config.SESTopicARN,
		"Message":   bounceMessage,
		"Timestamp": "2026-12-20T10:00:00Z",
	}
	raw := fixture.signEnvelope(t, envelope)
	events, err := fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, fixture.config)
	if err != nil {
		t.Fatalf("Parse bounce: %v", err)
	}
	if len(events) != 2 || events[0].Kind != KindHardBounce || events[1].Email != "other@example.com" || events[0].EventID != "sns-1|hard@example.com" {
		t.Fatalf("unexpected bounce events: %+v", events)
	}

	const complaintMessage = `{"notificationType":"Complaint","complaint":{"complainedRecipients":[{"emailAddress":"complaint@example.com"}]},"mail":{"messageId":"mail-2"}}`
	raw = fixture.signEnvelope(t, map[string]any{
		"Type":      "Notification",
		"MessageId": "sns-2",
		"TopicArn":  fixture.config.SESTopicARN,
		"Message":   complaintMessage,
		"Timestamp": "2026-12-20T10:05:00Z",
	})
	events, err = fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, fixture.config)
	if err != nil {
		t.Fatalf("Parse complaint: %v", err)
	}
	if len(events) != 1 || events[0].Kind != KindComplaint {
		t.Fatalf("unexpected complaint events: %+v", events)
	}

	// Transient bounce is a soft bounce.
	raw = fixture.signEnvelope(t, map[string]any{
		"Type":      "Notification",
		"MessageId": "sns-3",
		"TopicArn":  fixture.config.SESTopicARN,
		"Message":   `{"notificationType":"Bounce","bounce":{"bounceType":"Transient","bouncedRecipients":[{"emailAddress":"soft@example.com"}]},"mail":{"messageId":"mail-3"}}`,
		"Timestamp": "2026-12-20T10:10:00Z",
	})
	events, err = fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, fixture.config)
	if err != nil {
		t.Fatalf("Parse transient: %v", err)
	}
	if len(events) != 1 || events[0].Kind != KindSoftBounce {
		t.Fatalf("unexpected transient events: %+v", events)
	}
}

func TestSESAdapterRejectsBadSignatureAndTopic(t *testing.T) {
	fixture := newSESFixture(t)
	envelope := map[string]any{
		"Type":      "Notification",
		"MessageId": "sns-1",
		"TopicArn":  fixture.config.SESTopicARN,
		"Message":   `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"a@example.com"}]},"mail":{"messageId":"m"}}`,
		"Timestamp": "2026-12-20T10:00:00Z",
	}
	raw := fixture.signEnvelope(t, envelope)

	// Tampered payload invalidates the signature.
	tampered := strings.Replace(string(raw), "a@example.com", "b@example.com", 1)
	if _, err := fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), []byte(tampered), fixture.config); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("tampered: got %v, want ErrUnauthorized", err)
	}

	// A different topic is rejected before the message is parsed.
	otherTopic := fixture.config
	otherTopic.SESTopicARN = "arn:aws:sns:eu-central-1:123456789012:another-topic"
	if _, err := fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, otherTopic); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("other topic: got %v, want ErrUnauthorized", err)
	}

	// Unconfigured.
	if _, err := fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured: got %v, want ErrNotConfigured", err)
	}

	// Malformed envelope.
	if _, err := fixture.adapter().Parse(httptest.NewRequest(http.MethodPost, "/", nil), []byte("{"), fixture.config); !errors.Is(err, ErrMalformed) {
		t.Fatalf("malformed: got %v, want ErrMalformed", err)
	}
}

func TestSESAdapterSubscriptionConfirmation(t *testing.T) {
	fixture := newSESFixture(t)
	envelope := map[string]any{
		"Type":         "SubscriptionConfirmation",
		"MessageId":    "sns-confirm",
		"TopicArn":     fixture.config.SESTopicARN,
		"Message":      "You have chosen to subscribe",
		"Timestamp":    "2026-12-20T10:00:00Z",
		"SubscribeURL": "https://sns.eu-central-1.amazonaws.com/?Action=ConfirmSubscription&Token=abc",
		"Token":        "abc",
	}
	raw := fixture.signEnvelope(t, envelope)

	confirmed := ""
	adapter := fixture.adapter()
	adapter.ConfirmSubscription = func(url string) error {
		confirmed = url
		return nil
	}

	events, err := adapter.Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, fixture.config)
	if err != nil {
		t.Fatalf("Parse confirmation: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("confirmation must not produce events: %+v", events)
	}
	if confirmed != envelope["SubscribeURL"] {
		t.Fatalf("SubscribeURL not confirmed: %q", confirmed)
	}

	adapter.ConfirmSubscription = func(string) error { return errors.New("network down") }
	if _, err := adapter.Parse(httptest.NewRequest(http.MethodPost, "/", nil), raw, fixture.config); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("failed confirmation: got %v, want ErrUnauthorized", err)
	}
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func parseInt(value int64) string {
	return new(big.Int).SetInt64(value).String()
}
