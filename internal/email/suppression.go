package email

import (
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// ErrInvalidSuppression is returned for malformed suppression input.
var ErrInvalidSuppression = errors.New("invalid suppression")

// SuppressionStore is the persistence surface the suppression logic needs.
// *Repository implements it; tests supply a fake so the send path can be exercised
// without a database.
type SuppressionStore interface {
	IsSuppressed(appID uuid.UUID, email string, now time.Time) (bool, string, error)
	UpsertSuppression(suppression *models.EmailSuppression) error
	ListSuppressions(appID *uuid.UUID, query string, page, pageSize int) ([]models.EmailSuppression, int64, error)
	DeleteSuppression(id uuid.UUID) error
}

// suppressionStore returns the configured store, falling back to the repository.
func (s *Service) suppressionStore() SuppressionStore {
	if s.suppressions != nil {
		return s.suppressions
	}
	if s.repo != nil {
		return s.repo
	}
	return nil
}

// NormalizeSuppressionEmail lower-cases and validates an address for the suppression
// list, accepting the "Name <addr>" form as well as a bare address.
func NormalizeSuppressionEmail(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("%w: email is required", ErrInvalidSuppression)
	}

	if parsed, err := mail.ParseAddress(value); err == nil {
		value = parsed.Address
	}

	value = strings.ToLower(value)
	at := strings.LastIndex(value, "@")
	if at < 1 || at == len(value)-1 {
		return "", fmt.Errorf("%w: %q is not an email address", ErrInvalidSuppression, raw)
	}
	return value, nil
}

// ValidateSuppressionReason checks the reason against the supported set.
func ValidateSuppressionReason(reason string) error {
	switch reason {
	case models.SuppressionReasonHardBounce, models.SuppressionReasonSoftBounce,
		models.SuppressionReasonComplaint, models.SuppressionReasonManual:
		return nil
	}
	return fmt.Errorf("%w: reason must be one of %s, %s, %s, %s", ErrInvalidSuppression,
		models.SuppressionReasonHardBounce, models.SuppressionReasonSoftBounce,
		models.SuppressionReasonComplaint, models.SuppressionReasonManual)
}

// IsSuppressed reports whether an address must not be mailed for an application. A
// failed lookup sends anyway (availability over a hard stop) and is logged.
func (s *Service) IsSuppressed(appID uuid.UUID, toEmail string) bool {
	store := s.suppressionStore()
	if store == nil {
		return false
	}

	normalized, err := NormalizeSuppressionEmail(toEmail)
	if err != nil {
		return false
	}

	suppressed, reason, err := store.IsSuppressed(appID, normalized, time.Now().UTC())
	if err != nil {
		log.Printf("[email] suppression lookup failed for app=%s to=%s: %v (sending anyway)", appID, normalized, err)
		return false
	}
	if suppressed {
		log.Printf("[email] suppressed send to %s for app=%s reason=%s", normalized, appID, reason)
		metrics.EmailSuppressedSendsTotal.WithLabelValues(reason).Inc()
	}
	return suppressed
}

// Suppress adds or refreshes a suppression entry.
func (s *Service) Suppress(appID uuid.UUID, rawEmail, reason, source, note string, expiresAt *time.Time) (*models.EmailSuppression, error) {
	store := s.suppressionStore()
	if store == nil {
		return nil, errors.New("email repository not initialized")
	}

	normalized, err := NormalizeSuppressionEmail(rawEmail)
	if err != nil {
		return nil, err
	}

	if err := ValidateSuppressionReason(reason); err != nil {
		return nil, err
	}

	if source == "" {
		source = "manual"
	}
	if expiresAt != nil {
		utc := expiresAt.UTC()
		expiresAt = &utc
	}

	entry := &models.EmailSuppression{
		AppID:     appID,
		Email:     normalized,
		Reason:    reason,
		Source:    source,
		Note:      strings.TrimSpace(note),
		ExpiresAt: expiresAt,
	}

	if err := store.UpsertSuppression(entry); err != nil {
		return nil, fmt.Errorf("failed to store the suppression: %w", err)
	}

	log.Printf("[email] suppression added: app=%s to=%s reason=%s source=%s", appID, normalized, reason, source)
	return entry, nil
}

// ListSuppressions returns suppressions, newest first.
func (s *Service) ListSuppressions(appID *uuid.UUID, query string, page, pageSize int) ([]models.EmailSuppression, int64, error) {
	store := s.suppressionStore()
	if store == nil {
		return nil, 0, errors.New("email repository not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return store.ListSuppressions(appID, strings.TrimSpace(query), page, pageSize)
}

// RemoveSuppression deletes one suppression entry.
func (s *Service) RemoveSuppression(id uuid.UUID) error {
	store := s.suppressionStore()
	if store == nil {
		return errors.New("email repository not initialized")
	}
	return store.DeleteSuppression(id)
}
