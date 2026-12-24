package ingest

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
)

const dsnNow = "Tue, 23 Dec 2026 10:00:00 +0000"

func dsnFixture(reportType, boundary, body string) []byte {
	return []byte("From: MAILER-DAEMON@example.com\n" +
		"To: user@example.com\n" +
		"Subject: Delivery report\n" +
		"Message-ID: <report-1@example.com>\n" +
		"Date: " + dsnNow + "\n" +
		"MIME-Version: 1.0\n" +
		"Content-Type: multipart/report; report-type=" + reportType + "; boundary=\"" + boundary + "\"\n" +
		"\n" +
		body)
}

func TestParseDSNHardAndSoftRecipients(t *testing.T) {
	body := "--b1\n" +
		"Content-Type: text/plain\n" +
		"\n" +
		"Delivery failed for some recipients.\n" +
		"--b1\n" +
		"Content-Type: message/delivery-status\n" +
		"\n" +
		"Reporting-MTA: dns; mail.example.com\n" +
		"\n" +
		"Final-Recipient: rfc822; hard@example.com\n" +
		"Action: failed\n" +
		"Status: 5.1.1\n" +
		"Diagnostic-Code: smtp; 550 5.1.1 User unknown\n" +
		"\n" +
		"Final-Recipient: rfc822; soft@example.com\n" +
		"Action: delayed\n" +
		"Status: 4.4.1\n" +
		"Will-Retry-Until: Thu, 25 Dec 2026 10:00:00 +0000\n" +
		"\n" +
		"Final-Recipient: rfc822; ok@example.com\n" +
		"Action: delivered\n" +
		"\n" +
		"--b1--\n"

	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	events, err := ParseDSNMessage(dsnFixture("delivery-status", "b1", body), now)
	if err != nil {
		t.Fatalf("ParseDSNMessage: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 failed recipients (hard, soft), got %d: %+v", len(events), events)
	}

	if events[0].Kind != KindHardBounce || events[0].Email != "hard@example.com" {
		t.Fatalf("first event: %+v", events[0])
	}
	if events[0].EventID != "<report-1@example.com>|hard@example.com" {
		t.Fatalf("event id must use the report Message-ID: %q", events[0].EventID)
	}
	if events[1].Kind != KindSoftBounce || events[1].Email != "soft@example.com" {
		t.Fatalf("second event: %+v", events[1])
	}
	for _, event := range events {
		if !event.OccurredAt.Equal(now) {
			t.Fatalf("occurred at must come from the Date header, got %v", event.OccurredAt)
		}
	}
}

func TestParseDSNStatusClassification(t *testing.T) {
	cases := []struct {
		name   string
		action string
		status string
		want   *EventKind
	}{
		{"permanent status", "failed", "5.1.1", &[]EventKind{KindHardBounce}[0]},
		{"four-digit status", "failed", "4.2.2", &[]EventKind{KindSoftBounce}[0]},
		{"delayed action without status", "delayed", "", &[]EventKind{KindSoftBounce}[0]},
		{"delivered", "delivered", "", nil},
		{"relayed", "relayed", "2.0.0", nil},
		{"no status", "failed", "", nil},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			body := "--b2\nContent-Type: message/delivery-status\n\n" +
				"Final-Recipient: rfc822; user@example.com\n" +
				"Action: " + testCase.action + "\n" +
				"Status: " + testCase.status + "\n--b2--\n"
			events, err := ParseDSNMessage(dsnFixture("delivery-status", "b2", body), time.Now())
			if err != nil {
				t.Fatalf("ParseDSNMessage: %v", err)
			}
			if testCase.want == nil {
				if len(events) != 0 {
					t.Fatalf("expected no events, got %+v", events)
				}
				return
			}
			if len(events) != 1 || events[0].Kind != *testCase.want {
				t.Fatalf("got %+v, want kind %q", events, *testCase.want)
			}
		})
	}
}

func TestParseDSNComplaint(t *testing.T) {
	body := "--b3\n" +
		"Content-Type: text/plain\n" +
		"\n" +
		"This is an abuse report.\n" +
		"--b3\n" +
		"Content-Type: message/feedback-report\n" +
		"\n" +
		"Feedback-Type: abuse\n" +
		"User-Agent: ExampleGenerator/1.0\n" +
		"Version: 1\n" +
		"Original-Rcpt-To: complaint@example.com\n" +
		"--b3--\n"

	events, err := ParseDSNMessage(dsnFixture("feedback-report", "b3", body), time.Now())
	if err != nil {
		t.Fatalf("ParseDSNMessage: %v", err)
	}
	if len(events) != 1 || events[0].Kind != KindComplaint || events[0].Email != "complaint@example.com" {
		t.Fatalf("unexpected complaint events: %+v", events)
	}
}

func TestParseDSNIgnoresOtherReportsAndMail(t *testing.T) {
	// A fraud feedback report is not a delivery failure.
	fraudBody := "--b4\nContent-Type: message/feedback-report\n\nFeedback-Type: fraud\nOriginal-Rcpt-To: x@example.com\n--b4--\n"
	if events, err := ParseDSNMessage(dsnFixture("feedback-report", "b4", fraudBody), time.Now()); err != nil || len(events) != 0 {
		t.Fatalf("fraud report: events=%+v err=%v", events, err)
	}

	// A plain message is not a report.
	plain := []byte("From: a@example.com\nTo: b@example.com\nSubject: hi\nContent-Type: text/plain\n\nhello\n")
	if events, err := ParseDSNMessage(plain, time.Now()); err != nil || len(events) != 0 {
		t.Fatalf("plain message: events=%+v err=%v", events, err)
	}

	// A report without a boundary is malformed.
	malformed := []byte("From: a@example.com\nContent-Type: multipart/report; report-type=delivery-status\n\nbody\n")
	if _, err := ParseDSNMessage(malformed, time.Now()); !errors.Is(err, ErrMalformed) {
		t.Fatalf("report without boundary: got %v, want ErrMalformed", err)
	}
}

func TestMaildirReaderFetchesUnseenAndAcksByMoving(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Maildir flags use ':' in the file name, which Windows does not allow; CI runs this on Linux")
	}
	dir := t.TempDir()
	for _, subdir := range []string{"cur", "new"} {
		if err := os.MkdirAll(filepath.Join(dir, subdir), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	writeMail := func(subdir, name string) {
		if err := os.WriteFile(filepath.Join(dir, subdir, name), []byte("Subject: test\n\nbody"), 0o600); err != nil {
			t.Fatalf("write mail: %v", err)
		}
	}
	writeMail("new", "unseen-new")
	writeMail("cur", "unseen-cur")
	writeMail("cur", "seen-cur:2,S")

	reader := &MaildirReader{Dir: dir}
	messages, err := reader.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	ids := map[string]bool{}
	for _, message := range messages {
		ids[message.ID] = true
	}
	if len(messages) != 2 || !ids["new/unseen-new"] || !ids["cur/unseen-cur"] {
		t.Fatalf("expected the two unseen messages, got %+v", ids)
	}

	if err := reader.Ack(context.Background(), "new/unseen-new"); err != nil {
		t.Fatalf("Ack new: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cur", "unseen-new:2,S")); err != nil {
		t.Fatalf("new message must be moved to cur with the S flag: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new", "unseen-new")); !os.IsNotExist(err) {
		t.Fatalf("the original new/ file must be gone: %v", err)
	}

	if err := reader.Ack(context.Background(), "cur/unseen-cur"); err != nil {
		t.Fatalf("Ack cur: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cur", "unseen-cur:2,S")); err != nil {
		t.Fatalf("cur message must be renamed with S: %v", err)
	}

	// Acking an already-seen message is a no-op; invalid ids are rejected.
	if err := reader.Ack(context.Background(), "cur/seen-cur:2,S"); err != nil {
		t.Fatalf("Ack already seen: %v", err)
	}
	if err := reader.Ack(context.Background(), "../etc/passwd"); err == nil {
		t.Fatal("path traversal id must be rejected")
	}

	messages, err = reader.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch after Ack: %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("all messages should be seen now, got %+v", messages)
	}
}

func TestDSNPasswordEncryption(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	t.Setenv("WEBHOOK_SECRET_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION", "")
	t.Setenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS", "")
	t.Setenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION", "")

	encrypted, version, err := EncryptDSNPassword("imap-app-password")
	if err != nil {
		t.Fatalf("EncryptDSNPassword: %v", err)
	}
	if version != 1 || len(encrypted) == 0 {
		t.Fatalf("unexpected encryption result: version=%d len=%d", version, len(encrypted))
	}
	if strings.Contains(string(encrypted), "imap-app-password") {
		t.Fatal("the plaintext password must not appear in the ciphertext")
	}

	decrypted, err := DecryptDSNPassword(encrypted, version)
	if err != nil {
		t.Fatalf("DecryptDSNPassword: %v", err)
	}
	if decrypted != "imap-app-password" {
		t.Fatalf("decrypted password: %q", decrypted)
	}

	t.Setenv("WEBHOOK_SECRET_ENCRYPTION_KEY", "")
	if _, _, err := EncryptDSNPassword("x"); err == nil {
		t.Fatal("encrypting without a key must fail")
	}
	if _, err := DecryptDSNPassword(encrypted, version); err == nil {
		t.Fatal("decrypting without a key must fail")
	}
}

func TestReaderForApplication(t *testing.T) {
	app := &models.Application{EmailDSNMaildirPath: "/var/mail/dsn"}
	reader, err := readerForApplication(app, "INBOX")
	if err != nil {
		t.Fatalf("maildir reader: %v", err)
	}
	if _, ok := reader.(*MaildirReader); !ok {
		t.Fatalf("expected a MaildirReader, got %T", reader)
	}

	if _, err := readerForApplication(&models.Application{}, "INBOX"); err == nil {
		t.Fatal("an application without host or maildir must be rejected")
	}
	if _, err := readerForApplication(&models.Application{EmailDSNHost: "mail.example.com", EmailDSNUsername: "dsn"}, "INBOX"); err == nil {
		t.Fatal("IMAP without a password must be rejected")
	}
}
