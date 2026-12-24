package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/email"
	"github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EventEmailSuppressed is the activity-log event written for every automatic suppression.
const EventEmailSuppressed = "EMAIL_SUPPRESSED"

// maxWebhookBody bounds the request body an adapter will read.
const maxWebhookBody = 1 << 20

// Summary reports what one webhook request did, so a provider's delivery log (and a
// human debugging a missing bounce) can see the outcome.
type Summary struct {
	Received          int `json:"received"`
	Recorded          int `json:"recorded"`
	Suppressed        int `json:"suppressed"`
	BelowThreshold    int `json:"below_threshold"`
	Dropped           int `json:"dropped"`
	Duplicates        int `json:"duplicates"`
	AlreadySuppressed int `json:"already_suppressed"`
	Invalid           int `json:"invalid"`
}

// Store is the persistence surface the handler needs. It is an interface so the
// classification rules can be tested without a database.
type Store interface {
	LoadApplication(appID uuid.UUID) (*models.Application, error)
	RecordEvent(event *models.EmailBounceEvent) (created bool, err error)
	CountSoftBounces(appID uuid.UUID, emailAddress string, since time.Time) (int64, error)
	FindSuppression(appID uuid.UUID, emailAddress string, now time.Time) (*models.EmailSuppression, error)
	Suppress(appID uuid.UUID, emailAddress, reason, source, note string, expiresAt *time.Time) error
}

type gormStore struct {
	db    *gorm.DB
	email *email.Service
}

func (s *gormStore) LoadApplication(appID uuid.UUID) (*models.Application, error) {
	var app models.Application
	if err := s.db.First(&app, "id = ?", appID).Error; err != nil {
		return nil, err
	}
	return &app, nil
}

func (s *gormStore) RecordEvent(event *models.EmailBounceEvent) (bool, error) {
	result := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "provider"}, {Name: "event_key"}},
		DoNothing: true,
	}).Create(event)
	return result.RowsAffected > 0, result.Error
}

func (s *gormStore) CountSoftBounces(appID uuid.UUID, emailAddress string, since time.Time) (int64, error) {
	var count int64
	err := s.db.Model(&models.EmailBounceEvent{}).
		Where("app_id = ? AND email = ? AND event_type = ? AND created_at >= ?", appID, emailAddress, string(KindSoftBounce), since).
		Count(&count).Error
	return count, err
}

func (s *gormStore) FindSuppression(appID uuid.UUID, emailAddress string, now time.Time) (*models.EmailSuppression, error) {
	var entry models.EmailSuppression
	err := s.db.Where("app_id = ? AND email = ? AND (expires_at IS NULL OR expires_at > ?)", appID, emailAddress, now).
		Take(&entry).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

func (s *gormStore) Suppress(appID uuid.UUID, emailAddress, reason, source, note string, expiresAt *time.Time) error {
	if s.email == nil {
		return errors.New("email service is not configured")
	}
	_, err := s.email.Suppress(appID, emailAddress, reason, source, note, expiresAt)
	return err
}

// Handler ingests provider reports for one application.
type Handler struct {
	store    Store
	adapters map[string]Adapter
	now      func() time.Time
	audit    func(appID uuid.UUID, provider string, event Event, reason string)
}

// NewHandler wires the real database store, the email service (for suppression) and the
// three webhook adapters.
func NewHandler(db *gorm.DB, emailService *email.Service) *Handler {
	handler := &Handler{
		store: &gormStore{db: db, email: emailService},
		adapters: map[string]Adapter{
			"ses":      SESAdapter{},
			"sendgrid": SendGridAdapter{},
			"postmark": PostmarkAdapter{},
		},
		now:   time.Now,
		audit: defaultAudit,
	}
	return handler
}

// Ingest verifies and applies one webhook request. It is separated from the Gin handler
// so tests can drive it with a fake Store and recorded payloads.
func (h *Handler) Ingest(ctx context.Context, appID uuid.UUID, provider string, req *http.Request, body []byte) (Summary, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	adapter, ok := h.adapters[provider]
	if !ok {
		return Summary{}, ErrUnsupportedProvider
	}

	now := h.now().UTC()
	app, err := h.store.LoadApplication(appID)
	if err != nil {
		return Summary{}, err
	}

	cfg := ConfigFromApp(app, now)
	events, err := adapter.Parse(req, body, cfg)
	if err != nil {
		return Summary{}, err
	}

	return h.applyEvents(appID, provider, cfg, events, now)
}

// ApplyEvents applies already-parsed events. The DSN/ARF mailbox reader uses it after
// parsing a mailbox message; the classification and suppression rules are identical to
// the webhook path.
func (h *Handler) ApplyEvents(ctx context.Context, appID uuid.UUID, provider string, events []Event) (Summary, error) {
	_ = ctx

	now := h.now().UTC()
	app, err := h.store.LoadApplication(appID)
	if err != nil {
		return Summary{}, err
	}
	cfg := ConfigFromApp(app, now)
	return h.applyEvents(appID, strings.ToLower(strings.TrimSpace(provider)), cfg, events, now)
}

func (h *Handler) applyEvents(appID uuid.UUID, provider string, cfg Config, events []Event, now time.Time) (Summary, error) {
	summary := Summary{Received: len(events)}

	for _, event := range events {
		address, normalizeErr := email.NormalizeSuppressionEmail(event.Email)
		if normalizeErr != nil {
			summary.Invalid++
			continue
		}
		event.Email = address
		if event.EventID == "" {
			event.EventID = fmt.Sprintf("%s|%s|%s", address, event.Kind, event.OccurredAt.UTC().Format(time.RFC3339Nano))
		}
		occurredAt := event.OccurredAt
		if occurredAt.IsZero() {
			occurredAt = now
		}

		record := &models.EmailBounceEvent{
			AppID:      appID,
			Email:      address,
			Provider:   provider,
			EventKey:   event.EventID,
			EventType:  string(event.Kind),
			MessageID:  event.MessageID,
			OccurredAt: occurredAt,
		}
		created, recordErr := h.store.RecordEvent(record)
		if recordErr != nil {
			return summary, recordErr
		}
		if !created {
			summary.Duplicates++
			continue
		}
		summary.Recorded++

		existing, findErr := h.store.FindSuppression(appID, address, now)
		if findErr != nil {
			return summary, findErr
		}

		switch event.Kind {
		case KindDropped:
			// Provider-side drops and blocks need a human: recorded, never suppressed here.
			summary.Dropped++

		case KindHardBounce, KindComplaint:
			reason := models.SuppressionReasonHardBounce
			if event.Kind == KindComplaint {
				reason = models.SuppressionReasonComplaint
			}
			// A permanent report upgrades an active soft-bounce suppression; anything
			// already permanent is left alone.
			if existing != nil && existing.Reason != models.SuppressionReasonSoftBounce {
				summary.AlreadySuppressed++
				continue
			}
			if err := h.store.Suppress(appID, address, reason, provider,
				fmt.Sprintf("%s webhook: %s", provider, event.Kind), nil); err != nil {
				return summary, err
			}
			summary.Suppressed++
			h.recordAudit(appID, provider, event, reason)

		case KindSoftBounce:
			if existing != nil {
				summary.AlreadySuppressed++
				continue
			}
			count, countErr := h.store.CountSoftBounces(appID, address, now.Add(-cfg.SoftBounceWindow))
			if countErr != nil {
				return summary, countErr
			}
			if count < int64(cfg.SoftBounceThreshold) {
				summary.BelowThreshold++
				continue
			}
			expiresAt := now.Add(cfg.SoftBounceExpiry)
			note := fmt.Sprintf("%s webhook: soft bounce threshold reached (%d in %s)", provider, count, cfg.SoftBounceWindow)
			if err := h.store.Suppress(appID, address, models.SuppressionReasonSoftBounce, provider, note, &expiresAt); err != nil {
				return summary, err
			}
			summary.Suppressed++
			h.recordAudit(appID, provider, event, models.SuppressionReasonSoftBounce)
		}
	}

	return summary, nil
}

func (h *Handler) recordAudit(appID uuid.UUID, provider string, event Event, reason string) {
	if h.audit == nil {
		return
	}
	h.audit(appID, provider, event, reason)
}

// defaultAudit writes the EMAIL_SUPPRESSED activity-log entry. The event is classified as
// important in the logging configuration, so the anomaly gate that filters informational
// events cannot drop it.
func defaultAudit(appID uuid.UUID, provider string, event Event, reason string) {
	service := log.GetLogService()
	if service == nil {
		return
	}
	service.LogActivity(appID, uuid.Nil, EventEmailSuppressed, "", "", map[string]interface{}{
		"provider":   provider,
		"event":      string(event.Kind),
		"email":      event.Email,
		"reason":     reason,
		"message_id": event.MessageID,
	})
}

// Handle processes POST /webhooks/email/:provider/:app_id.
// @Summary Ingest an email provider webhook
// @Description Receives bounce and complaint reports from an email provider (ses, sendgrid, postmark), verifies the provider's signature/credentials and applies the suppression rules configured for the application.
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param provider path string true "Provider: ses, sendgrid or postmark"
// @Param app_id path string true "Application UUID"
// @Success 200 {object} Summary
// @Failure 400 {object} dto.ErrorResponse
// @Failure 401 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Router /webhooks/email/{provider}/{app_id} [post]
func (h *Handler) Handle(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "invalid app id"})
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBody))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "request body is too large"})
		return
	}

	summary, err := h.Ingest(c.Request.Context(), appID, c.Param("provider"), c.Request, body)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, summary)
	case errors.Is(err, ErrUnauthorized):
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "webhook authentication failed"})
	case errors.Is(err, ErrNotConfigured):
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: "provider is not configured for this application"})
	case errors.Is(err, ErrMalformed):
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "malformed webhook payload"})
	case errors.Is(err, ErrUnsupportedProvider):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "unsupported email provider"})
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "application not found"})
	default:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "failed to process the webhook"})
	}
}
