package ingest

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"gorm.io/gorm"
)

// Message is one raw mailbox message and the identifier the reader uses to acknowledge it.
type Message struct {
	ID  string
	Raw []byte
}

// Reader is the mailbox side of the DSN/ARF ingestion: Fetch returns unprocessed messages,
// Ack marks one as seen after its events were stored, and Close releases the connection.
type Reader interface {
	Fetch(ctx context.Context) ([]Message, error)
	Ack(ctx context.Context, id string) error
	Close() error
}

// ─── Credential encryption ─────────────────────────────────────────────────────

// credentialCipher builds the keyring used to protect the IMAP password at rest. It is
// the same webhook encryption keyring (WEBHOOK_SECRET_ENCRYPTION_KEY with the optional
// version/previous variables), so a key rotation can decrypt old passwords while new
// saves use the current version.
func credentialCipher() (*webhook.Cipher, error) {
	currentVersion, err := webhook.ParseKeyVersion(os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION"), webhook.CurrentSecretKeyVersion)
	if err != nil {
		return nil, err
	}
	previousVersion, err := webhook.ParseKeyVersion(os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION"), 0)
	if err != nil {
		return nil, err
	}
	return webhook.NewRotatingCipher(
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY"),
		currentVersion,
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS"),
		previousVersion,
	)
}

// EncryptDSNPassword seals an IMAP password for storage. The plaintext is needed to log in,
// so it cannot be hashed; it is AES-256-GCM ciphertext under the webhook keyring and the
// key version is stored next to it. The key must be configured for IMAP ingestion.
func EncryptDSNPassword(password string) ([]byte, int16, error) {
	cipher, err := credentialCipher()
	if err != nil {
		return nil, 0, err
	}
	if cipher == nil {
		return nil, 0, errors.New("WEBHOOK_SECRET_ENCRYPTION_KEY is not set; it encrypts the DSN mailbox password at rest, or use a Maildir path instead of IMAP")
	}
	encrypted, version, err := cipher.Encrypt(password)
	if err != nil {
		return nil, 0, fmt.Errorf("encrypt DSN mailbox password: %w", err)
	}
	return encrypted, version, nil
}

// DecryptDSNPassword opens a stored IMAP password with the keyring and the row's version.
func DecryptDSNPassword(encrypted []byte, version int16) (string, error) {
	cipher, err := credentialCipher()
	if err != nil {
		return "", err
	}
	if cipher == nil {
		return "", errors.New("WEBHOOK_SECRET_ENCRYPTION_KEY is not set; cannot decrypt the DSN mailbox password")
	}
	return cipher.Decrypt(encrypted, version)
}

// ─── Maildir reader ────────────────────────────────────────────────────────────

// MaildirReader reads a local Maildir (new/ and cur/). Messages already flagged S in cur/
// are skipped; Ack moves the file to cur/ with the S flag, so it is never deleted.
type MaildirReader struct {
	Dir string
}

// Fetch returns the unprocessed messages in new/ and the unflagged files in cur/.
func (r *MaildirReader) Fetch(ctx context.Context) ([]Message, error) {
	messages := make([]Message, 0)

	for _, subdir := range []string{"new", "cur"} {
		entries, err := os.ReadDir(filepath.Join(r.Dir, subdir))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read maildir %s/%s: %w", r.Dir, subdir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if subdir == "cur" && hasSeenFlag(entry.Name()) {
				continue
			}
			select {
			case <-ctx.Done():
				return messages, ctx.Err()
			default:
			}
			// #nosec G304 -- path is the configured Maildir directory plus a directory entry
			// name returned by ReadDir, not request-controlled input.
			raw, readErr := os.ReadFile(filepath.Join(r.Dir, subdir, entry.Name()))
			if readErr != nil {
				return nil, fmt.Errorf("read maildir message %s/%s: %w", subdir, entry.Name(), readErr)
			}
			messages = append(messages, Message{ID: subdir + "/" + entry.Name(), Raw: raw})
		}
	}

	return messages, nil
}

// Ack marks a message seen by moving it into cur/ with the S flag (new messages are moved,
// cur messages renamed). Only the file name and the subdirectory are trusted from id.
func (r *MaildirReader) Ack(ctx context.Context, id string) error {
	_ = ctx

	subdir, name, ok := strings.Cut(id, "/")
	if !ok || (subdir != "new" && subdir != "cur") || name == "" || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid maildir message id %q", id)
	}
	if subdir == "cur" && hasSeenFlag(name) {
		return nil
	}

	targetName := name
	if index := strings.LastIndex(name, ":2,"); index >= 0 {
		flags := name[index+3:]
		if !strings.Contains(flags, "S") {
			flags += "S"
		}
		targetName = name[:index+3] + flags
	} else {
		targetName += ":2,S"
	}

	if err := os.Rename(filepath.Join(r.Dir, subdir, name), filepath.Join(r.Dir, "cur", targetName)); err != nil {
		return fmt.Errorf("mark maildir message seen: %w", err)
	}
	return nil
}

// Close is a no-op for a directory reader.
func (r *MaildirReader) Close() error { return nil }

func hasSeenFlag(name string) bool {
	index := strings.LastIndex(name, ":2,")
	if index < 0 {
		return false
	}
	return strings.Contains(name[index+3:], "S")
}

// ─── IMAP reader ───────────────────────────────────────────────────────────────

// IMAPReader reads unseen messages over IMAP over TLS and marks them seen with UidStore.
// The connection is opened lazily and reused for Fetch/Ack until Close.
type IMAPReader struct {
	Host     string
	Port     int
	Username string
	Password string
	Mailbox  string

	conn *client.Client
}

// Fetch opens the mailbox and returns the unseen messages with their raw bytes.
func (r *IMAPReader) Fetch(ctx context.Context) ([]Message, error) {
	conn, err := r.connect()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	criteria := imap.NewSearchCriteria()
	criteria.WithoutFlags = []string{imap.SeenFlag}
	ids, err := conn.Search(criteria)
	if err != nil {
		return nil, fmt.Errorf("imap search: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(ids...)
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchUid, section.FetchItem()}

	messages := make(chan *imap.Message, 10)
	done := make(chan error, 1)
	go func() {
		done <- conn.Fetch(seqset, items, messages)
	}()

	out := make([]Message, 0, len(ids))
	for message := range messages {
		body := message.GetBody(section)
		if body == nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(body, 2<<20))
		if readErr != nil {
			continue
		}
		out = append(out, Message{ID: strconv.FormatUint(uint64(message.Uid), 10), Raw: raw})
	}
	if fetchErr := <-done; fetchErr != nil {
		return nil, fmt.Errorf("imap fetch: %w", fetchErr)
	}
	return out, nil
}

// Ack marks one message as \Seen by UID, so the next search does not return it.
func (r *IMAPReader) Ack(ctx context.Context, id string) error {
	_ = ctx

	conn, err := r.connect()
	if err != nil {
		return err
	}
	uid, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		return fmt.Errorf("invalid imap message id %q", id)
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uint32(uid))
	return conn.UidStore(seqset, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.SeenFlag}, nil)
}

// Close logs out of the mailbox.
func (r *IMAPReader) Close() error {
	if r.conn == nil {
		return nil
	}
	err := r.conn.Logout()
	r.conn = nil
	return err
}

func (r *IMAPReader) connect() (*client.Client, error) {
	if r.conn != nil {
		return r.conn, nil
	}

	port := r.Port
	if port <= 0 {
		port = 993
	}
	address := net.JoinHostPort(r.Host, strconv.Itoa(port))

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := client.DialWithDialerTLS(dialer, address, &tls.Config{
		ServerName: r.Host,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return nil, fmt.Errorf("imap connect %s: %w", address, err)
	}
	if err := conn.Login(r.Username, r.Password); err != nil {
		_ = conn.Logout()
		return nil, fmt.Errorf("imap login: %w", err)
	}
	if _, err := conn.Select(r.Mailbox, false); err != nil {
		_ = conn.Logout()
		return nil, fmt.Errorf("imap select %s: %w", r.Mailbox, err)
	}

	r.conn = conn
	return conn, nil
}

// ─── Polling ───────────────────────────────────────────────────────────────────

// StartDSNPollers starts the background DSN/ARF reader for every application with DSN
// ingestion enabled. It polls immediately and then on the interval. Failures are logged
// and retried on the next tick; a broken mailbox never stops the process or other
// applications' mailboxes.
func StartDSNPollers(ctx context.Context, db *gorm.DB, handler *Handler, interval time.Duration, mailbox string) {
	if db == nil || handler == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	mailbox = strings.TrimSpace(mailbox)
	if mailbox == "" {
		mailbox = "INBOX"
	}

	log.Printf("[email] DSN mailbox reader started (interval %s, mailbox %s)", interval, mailbox)

	poll := func() {
		pollDSNMailboxes(ctx, db, handler, mailbox)
	}
	poll()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}

func pollDSNMailboxes(ctx context.Context, db *gorm.DB, handler *Handler, mailbox string) {
	var apps []models.Application
	if err := db.Where("email_dsn_enabled = ?", true).Find(&apps).Error; err != nil {
		log.Printf("[email] DSN reader: failed to list applications: %v", err)
		return
	}

	for i := range apps {
		if ctx.Err() != nil {
			return
		}
		processDSNApplication(ctx, &apps[i], handler, mailbox)
	}
}

func processDSNApplication(ctx context.Context, app *models.Application, handler *Handler, mailbox string) {
	reader, err := readerForApplication(app, mailbox)
	if err != nil {
		log.Printf("[email] DSN reader: app %s: %v", app.ID, err)
		return
	}
	defer reader.Close()

	messages, err := reader.Fetch(ctx)
	if err != nil {
		log.Printf("[email] DSN reader: app %s: fetch failed: %v", app.ID, err)
		return
	}

	for _, message := range messages {
		events, parseErr := ParseDSNMessage(message.Raw, time.Now().UTC())
		if parseErr != nil {
			// Not acknowledged: a malformed message stays unread and is retried (and
			// logged) on the next poll so an operator can inspect it.
			log.Printf("[email] DSN reader: app %s: message %s could not be parsed: %v", app.ID, message.ID, parseErr)
			continue
		}
		if len(events) > 0 {
			if _, applyErr := handler.ApplyEvents(ctx, app.ID, "dsn", events); applyErr != nil {
				log.Printf("[email] DSN reader: app %s: failed to store events from message %s: %v (will retry)", app.ID, message.ID, applyErr)
				continue
			}
		}
		if ackErr := reader.Ack(ctx, message.ID); ackErr != nil {
			log.Printf("[email] DSN reader: app %s: failed to mark message %s seen: %v", app.ID, message.ID, ackErr)
		}
	}
}

// readerForApplication picks the reader for an application: a Maildir path wins over IMAP.
func readerForApplication(app *models.Application, mailbox string) (Reader, error) {
	if path := strings.TrimSpace(app.EmailDSNMaildirPath); path != "" {
		return &MaildirReader{Dir: path}, nil
	}
	if strings.TrimSpace(app.EmailDSNHost) == "" {
		return nil, errors.New("neither an IMAP host nor a Maildir path is configured")
	}
	if strings.TrimSpace(app.EmailDSNUsername) == "" {
		return nil, errors.New("IMAP username is not configured")
	}
	if len(app.EmailDSNPasswordEnc) == 0 {
		return nil, errors.New("IMAP password is not configured")
	}
	password, err := DecryptDSNPassword(app.EmailDSNPasswordEnc, app.EmailDSNPasswordKeyVer)
	if err != nil {
		return nil, fmt.Errorf("decrypt IMAP password: %w", err)
	}
	port := app.EmailDSNPort
	if port <= 0 {
		port = 993
	}
	return &IMAPReader{
		Host:     strings.TrimSpace(app.EmailDSNHost),
		Port:     port,
		Username: strings.TrimSpace(app.EmailDSNUsername),
		Password: password,
		Mailbox:  mailbox,
	}, nil
}
