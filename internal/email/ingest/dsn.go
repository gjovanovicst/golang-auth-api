package ingest

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"time"
)

// ParseDSNMessage parses a raw RFC 5322 message that is a Delivery Status Notification
// (RFC 3464) or an Abuse Reporting Format complaint (RFC 5965).
//
// It returns one neutral event per failed recipient: status 5.x.x (or Action: failed with
// a permanent status) is a hard bounce, status 4.x.x or Action: delayed is a soft bounce,
// and a feedback report with Feedback-Type: abuse becomes a complaint. Delivered/relayed
// reports and messages that are not multipart/report with a delivery-status or
// feedback-report part yield no events (nil, nil) — those are not failures.
func ParseDSNMessage(raw []byte, now time.Time) ([]Event, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot parse message headers: %v", ErrMalformed, err)
	}

	contentType := message.Header.Get("Content-Type")
	if strings.TrimSpace(contentType) == "" {
		return nil, nil
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid Content-Type: %v", ErrMalformed, err)
	}
	if !strings.EqualFold(mediaType, "multipart/report") {
		return nil, nil
	}

	reportType := strings.ToLower(strings.TrimSpace(params["report-type"]))
	if reportType != "delivery-status" && reportType != "feedback-report" {
		return nil, nil
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, fmt.Errorf("%w: report has no boundary", ErrMalformed)
	}

	messageID := strings.TrimSpace(message.Header.Get("Message-ID"))
	if messageID == "" {
		sum := sha256.Sum256(raw)
		messageID = "<" + hex.EncodeToString(sum[:]) + ">"
	}

	occurredAt := now
	if date, dateErr := message.Header.Date(); dateErr == nil {
		occurredAt = date.UTC()
	}

	events := make([]Event, 0)
	reader := multipart.NewReader(message.Body, boundary)
	for {
		part, partErr := reader.NextPart()
		if errors.Is(partErr, io.EOF) {
			break
		}
		if partErr != nil {
			return events, fmt.Errorf("%w: cannot read report part: %v", ErrMalformed, partErr)
		}

		partType, _, typeErr := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if typeErr != nil {
			_ = part.Close()
			continue
		}

		switch strings.ToLower(partType) {
		case "message/delivery-status":
			parsed, parseErr := parseDeliveryStatus(part, messageID, occurredAt)
			_ = part.Close()
			if parseErr != nil {
				return events, parseErr
			}
			events = append(events, parsed...)
		case "message/feedback-report":
			parsed, parseErr := parseFeedbackReport(part, messageID, occurredAt)
			_ = part.Close()
			if parseErr != nil {
				return events, parseErr
			}
			events = append(events, parsed...)
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
			_ = part.Close()
		}
	}

	return events, nil
}

// parseDeliveryStatus reads the RFC 3464 per-recipient blocks. The first block describes
// the report itself and has no Final-Recipient, so it is skipped by simply requiring that
// field.
func parseDeliveryStatus(reader io.Reader, messageID string, occurredAt time.Time) ([]Event, error) {
	data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read delivery-status part: %v", ErrMalformed, err)
	}

	events := make([]Event, 0)
	for _, block := range reportBlocks(string(data)) {
		fields := fieldMap(block)

		finalRecipient := fields["final-recipient"]
		if finalRecipient == "" {
			continue
		}
		address := recipientAddress(finalRecipient)
		if address == "" {
			continue
		}

		action := strings.ToLower(strings.TrimSpace(fields["action"]))
		status := strings.TrimSpace(fields["status"])

		var kind EventKind
		switch {
		case strings.HasPrefix(status, "5"):
			kind = KindHardBounce
		case strings.HasPrefix(status, "4"), action == "delayed":
			kind = KindSoftBounce
		default:
			// delivered, relayed, expanded, or no status at all: not a failure
			continue
		}

		events = append(events, Event{
			Kind:       kind,
			Email:      address,
			EventID:    messageID + "|" + strings.ToLower(address),
			MessageID:  messageID,
			OccurredAt: occurredAt,
		})
	}
	return events, nil
}

// parseFeedbackReport reads the RFC 5965 feedback-report fields. Only Feedback-Type:
// abuse becomes a complaint; ARF also carries fraud, virus and other types that are not
// delivery failures.
func parseFeedbackReport(reader io.Reader, messageID string, occurredAt time.Time) ([]Event, error) {
	data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read feedback-report part: %v", ErrMalformed, err)
	}

	fields := fieldMap(string(data))
	if strings.ToLower(strings.TrimSpace(fields["feedback-type"])) != "abuse" {
		return nil, nil
	}

	recipient := fields["original-rcpt-to"]
	if recipient == "" {
		recipient = fields["rcpt-to"]
	}
	address := recipientAddress(recipient)
	if address == "" {
		return nil, nil
	}

	return []Event{{
		Kind:       KindComplaint,
		Email:      address,
		EventID:    messageID + "|" + strings.ToLower(address),
		MessageID:  messageID,
		OccurredAt: occurredAt,
	}}, nil
}

// reportBlocks splits a delivery-status part on blank lines (CRLF or LF line endings).
func reportBlocks(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")

	blocks := make([]string, 0)
	current := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(current) > 0 {
				blocks = append(blocks, strings.Join(current, "\n"))
				current = current[:0]
			}
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		blocks = append(blocks, strings.Join(current, "\n"))
	}
	return blocks
}

// fieldMap parses "Name: value" lines with RFC-style folded continuations. Keys are
// lower-cased.
func fieldMap(block string) map[string]string {
	fields := make(map[string]string)
	lastKey := ""

	scanner := bufio.NewScanner(strings.NewReader(block))
	scanner.Buffer(make([]byte, 0, 8*1024), 256*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && lastKey != "" {
			fields[lastKey] += " " + strings.TrimSpace(line)
			continue
		}
		key, value, found := strings.Cut(line, ":")
		if !found {
			lastKey = ""
			continue
		}
		lastKey = strings.ToLower(strings.TrimSpace(key))
		fields[lastKey] = strings.TrimSpace(value)
	}
	return fields
}

// recipientAddress strips the address type and angle brackets from a DSN recipient field
// ("rfc822; user@example.com" or "<user@example.com>").
func recipientAddress(value string) string {
	value = strings.TrimSpace(value)
	if _, after, found := strings.Cut(value, ";"); found {
		value = strings.TrimSpace(after)
	}
	value = strings.Trim(value, "<>")
	return strings.TrimSpace(value)
}
