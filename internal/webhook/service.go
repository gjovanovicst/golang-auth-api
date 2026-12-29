package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	retryWorkerPoll  = 30 * time.Second
	retryClaimLease  = 2 * time.Minute
	maxResponseBytes = 1024 // Store first 1 KB of response body
	secretPrefix     = "whsec_"

	// redeliverBatchLimit caps how many terminal failures one "retry all" call
	// inspects, and how many attempts it may queue. Both are deliberately small:
	// a bulk redelivery is an operator action, not a replay engine.
	redeliverBatchLimit = 200
	maxBulkRedeliveries = 50

	// auditEventRedelivered is the activity log event type written for every
	// manual redelivery, so operators can trace who replayed what.
	auditEventRedelivered = "WEBHOOK_REDELIVERED"
	auditSeverity         = "IMPORTANT"
)

// Errors returned by the redelivery paths. Handlers map them onto HTTP statuses.
var (
	// ErrDeliveryNotFound means no delivery row carries the requested ID.
	ErrDeliveryNotFound = errors.New("delivery not found")
	// ErrEndpointNotFound means the endpoint the delivery belongs to no longer exists.
	ErrEndpointNotFound = errors.New("webhook endpoint not found")
	// ErrEndpointInactive means the endpoint was deleted or switched off.
	ErrEndpointInactive = errors.New("webhook endpoint is inactive")
)

// Service manages webhook endpoint registration, event dispatching, HMAC signing,
// and the background retry worker.
type Service struct {
	repo       *Repository
	cipher     *Cipher
	stopCh     chan struct{}
	stopOnce   sync.Once
	workerDone chan struct{}
	workerID   string
	deliveries sync.WaitGroup
}

// NewService creates a new webhook service and starts the background retry worker.
// secretCipher may be nil when WEBHOOK_SECRET_ENCRYPTION_KEY is not configured; the
// service then refuses to create or sign endpoints (see EnsureKeyMaterial).
func NewService(repo *Repository, secretCipher *Cipher) *Service {
	s := &Service{
		repo:       repo,
		cipher:     secretCipher,
		stopCh:     make(chan struct{}),
		workerDone: make(chan struct{}),
		workerID:   uuid.NewString(),
	}
	go func() {
		defer close(s.workerDone)
		s.retryWorker()
	}()
	return s
}

// Stop closes the retry worker's stop channel. It is safe to call more than once and
// does not wait for in-flight deliveries.
func (s *Service) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
}

// Wait drains the retry worker and any delivery goroutines started by it or by manual
// redelivery, bounded by ctx. Callers should stop accepting new work before Wait.
func (s *Service) Wait(ctx context.Context) {
	select {
	case <-s.workerDone:
	case <-ctx.Done():
		log.Printf("[webhook] shutdown drain timed out waiting for retry worker: %v", ctx.Err())
		return
	}

	done := make(chan struct{})
	go func() {
		s.deliveries.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		log.Printf("[webhook] shutdown drain timed out waiting for in-flight deliveries: %v", ctx.Err())
	}
}

// ShutdownWithContext stops the retry worker and waits for its in-flight deliveries,
// bounded by ctx. It is safe to call after Stop/Wait as part of a shutdown sequence.
func (s *Service) ShutdownWithContext(ctx context.Context) {
	s.Stop()
	s.Wait(ctx)
}

// Shutdown is the compatibility helper used by defer-based callers; it allows 30 seconds
// for worker/delivery drain.
func (s *Service) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s.ShutdownWithContext(ctx)
}

func (s *Service) launchDelivery(ep models.WebhookEndpoint, d *models.WebhookDelivery, payload []byte) {
	s.deliveries.Add(1)
	go func() {
		defer s.deliveries.Done()
		s.deliver(ep, d, payload)
	}()
}

// ============================================================================
// Endpoint management
// ============================================================================

// RegisterEndpoint creates a new webhook endpoint.
// Returns the created endpoint AND the plaintext secret (shown only once).
// The secret is persisted encrypted; the plaintext is never stored.
func (s *Service) RegisterEndpoint(appID uuid.UUID, eventType, url string, policy RetryPolicy) (*models.WebhookEndpoint, string, error) {
	// Validate event type
	if !isValidEventType(eventType) {
		return nil, "", fmt.Errorf("unsupported event type: %s", eventType)
	}
	url = strings.TrimSpace(url)
	if err := validateWebhookURL(url); err != nil {
		return nil, "", err
	}

	policy = policy.WithDefaults()
	if validationErr := ValidateRetryPolicy(policy); validationErr != nil {
		return nil, "", validationErr
	}

	plaintextSecret, err := generateSecret()
	if err != nil {
		return nil, "", err
	}

	encryptedSecret, keyVersion, err := s.cipher.Encrypt(plaintextSecret)
	if err != nil {
		return nil, "", fmt.Errorf("failed to encrypt webhook secret: %w", err)
	}

	ep := &models.WebhookEndpoint{
		AppID:                 appID,
		EventType:             eventType,
		URL:                   url,
		SecretEnc:             encryptedSecret,
		SecretKeyVersion:      keyVersion,
		MaxAttempts:           policy.MaxAttempts,
		RequestTimeoutSeconds: policy.RequestTimeoutSeconds,
		Backoff:               policy.Backoff,
		RetryDisabled:         policy.Disabled,
		IsActive:              true,
	}

	if err := s.repo.CreateEndpoint(ep); err != nil {
		return nil, "", fmt.Errorf("failed to create webhook endpoint: %w", err)
	}

	return ep, plaintextSecret, nil
}

// GetEndpoint returns a single webhook endpoint by ID.
func (s *Service) GetEndpoint(id uuid.UUID) (*models.WebhookEndpoint, error) {
	return s.repo.GetEndpointByID(id)
}

// ListEndpointsByApp returns paginated endpoints for an application.
func (s *Service) ListEndpointsByApp(appID uuid.UUID, page, pageSize int) ([]models.WebhookEndpoint, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return s.repo.ListEndpointsByApp(appID, page, pageSize)
}

// ListAllEndpoints returns paginated endpoints across all apps (admin use).
func (s *Service) ListAllEndpoints(page, pageSize int) ([]models.WebhookEndpoint, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return s.repo.ListAllEndpoints(page, pageSize)
}

// ListAllEndpointsInOrganization returns paginated endpoints, optionally scoped to an
// organization's applications (admin use).
func (s *Service) ListAllEndpointsInOrganization(page, pageSize int, organizationID string) ([]models.WebhookEndpoint, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	return s.repo.ListAllEndpointsInOrganization(page, pageSize, organizationID)
}

// AppBelongsToOrganization reports whether an application belongs to the organization.
func (s *Service) AppBelongsToOrganization(appID, organizationID string) (bool, error) {
	return s.repo.AppBelongsToOrganization(appID, organizationID)
}

// EndpointBelongsToOrganization reports whether an endpoint belongs to the organization.
func (s *Service) EndpointBelongsToOrganization(endpointID, organizationID string) (bool, error) {
	return s.repo.EndpointBelongsToOrganization(endpointID, organizationID)
}

// DeliveryBelongsToOrganization reports whether a delivery belongs to the organization.
func (s *Service) DeliveryBelongsToOrganization(deliveryID, organizationID string) (bool, error) {
	return s.repo.DeliveryBelongsToOrganization(deliveryID, organizationID)
}

// SetEndpointActive enables or disables a webhook endpoint.
func (s *Service) SetEndpointActive(id uuid.UUID, isActive bool) error {
	return s.repo.UpdateEndpointActive(id, isActive)
}

// DeleteEndpoint soft-deletes a webhook endpoint.
func (s *Service) DeleteEndpoint(id uuid.UUID) error {
	return s.repo.SoftDeleteEndpoint(id)
}

// RotateEndpointSecret generates a new signing secret for an endpoint, stores it
// encrypted and returns the plaintext exactly once. In-flight deliveries keep using
// the secret loaded when they started.
func (s *Service) RotateEndpointSecret(id uuid.UUID) (*models.WebhookEndpoint, string, error) {
	ep, err := s.repo.GetEndpointByID(id)
	if err != nil {
		return nil, "", err
	}

	plaintextSecret, err := generateSecret()
	if err != nil {
		return nil, "", err
	}

	encryptedSecret, keyVersion, err := s.cipher.Encrypt(plaintextSecret)
	if err != nil {
		return nil, "", fmt.Errorf("failed to encrypt webhook secret: %w", err)
	}

	if err := s.repo.SetEndpointSecret(ep.ID, encryptedSecret, keyVersion); err != nil {
		return nil, "", fmt.Errorf("failed to store rotated webhook secret: %w", err)
	}

	ep.SecretEnc = encryptedSecret
	ep.SecretKeyVersion = keyVersion
	ep.Secret = ""

	return ep, plaintextSecret, nil
}

// BackfillPlaintextSecrets encrypts every legacy plaintext secret and clears the
// plaintext column. It is idempotent and runs once at startup. An installation with
// no legacy rows starts normally without a key; the failure only fires when there is
// actually plaintext to encrypt.
func (s *Service) BackfillPlaintextSecrets() (int, error) {
	endpoints, err := s.repo.ListEndpointsWithPlaintextSecret()
	if err != nil {
		return 0, fmt.Errorf("failed to list webhook endpoints with a plaintext secret: %w", err)
	}
	if len(endpoints) == 0 {
		return 0, nil
	}
	if s.cipher == nil {
		return 0, fmt.Errorf("%w: %d endpoint(s) still store a plaintext secret", ErrEncryptionKeyMissing, len(endpoints))
	}

	migrated := 0
	for i := range endpoints {
		encryptedSecret, keyVersion, encryptErr := s.cipher.Encrypt(endpoints[i].Secret)
		if encryptErr != nil {
			return migrated, fmt.Errorf("failed to encrypt secret of endpoint %s: %w", endpoints[i].ID, encryptErr)
		}
		if storeErr := s.repo.SetEndpointSecret(endpoints[i].ID, encryptedSecret, keyVersion); storeErr != nil {
			return migrated, fmt.Errorf("failed to store encrypted secret for endpoint %s: %w", endpoints[i].ID, storeErr)
		}
		migrated++
	}

	return migrated, nil
}

// EnsureKeyMaterial fails when the encryption key is missing but rows already depend
// on it, or when legacy plaintext secrets are waiting for a backfill. Call it before
// BackfillPlaintextSecrets so a misconfigured instance never serves traffic.
func (s *Service) EnsureKeyMaterial() error {
	encrypted, err := s.repo.CountEncryptedEndpoints()
	if err != nil {
		return fmt.Errorf("failed to count encrypted webhook secrets: %w", err)
	}

	if s.cipher == nil {
		plaintext, countErr := s.repo.CountPlaintextEndpoints()
		if countErr != nil {
			return fmt.Errorf("failed to count plaintext webhook secrets: %w", countErr)
		}
		if encrypted > 0 {
			return fmt.Errorf("%w: %d endpoint(s) store an encrypted secret that cannot be read", ErrEncryptionKeyMissing, encrypted)
		}
		if plaintext > 0 {
			return fmt.Errorf("%w: %d endpoint(s) still store a plaintext secret", ErrEncryptionKeyMissing, plaintext)
		}
		return nil
	}

	// Every version present in the table must have a key, otherwise deliveries would fail
	// at signing time with a dead letter instead of at startup with a clear message.
	versions, err := s.repo.DistinctSecretKeyVersions()
	if err != nil {
		return fmt.Errorf("failed to read stored webhook key versions: %w", err)
	}
	for _, version := range versions {
		if !s.cipher.CanDecryptVersion(version) {
			return fmt.Errorf("%w: rows use key version %d, configured versions are %v",
				ErrUnknownKeyVersion, version, s.cipher.Versions())
		}
	}

	return nil
}

// ============================================================================
// Delivery log queries
// ============================================================================

// ListDeliveriesByEndpoint returns paginated delivery history for an endpoint.
// The EndpointID of the filter is always taken from the argument, so a caller
// cannot widen the query through a query parameter. An AppID already present in
// the filter is kept: it only narrows the result further.
func (s *Service) ListDeliveriesByEndpoint(endpointID uuid.UUID, filter DeliveryFilter, page, pageSize int) ([]models.WebhookDelivery, int64, error) {
	filter.EndpointID = &endpointID
	page, pageSize = normalizePage(page, pageSize)
	return s.repo.ListDeliveries(filter, page, pageSize)
}

// ListDeliveriesByApp returns paginated delivery history across all endpoints for an app.
func (s *Service) ListDeliveriesByApp(appID uuid.UUID, filter DeliveryFilter, page, pageSize int) ([]models.WebhookDelivery, int64, error) {
	filter.AppID = &appID
	page, pageSize = normalizePage(page, pageSize)
	return s.repo.ListDeliveries(filter, page, pageSize)
}

// CountTerminalFailures reports how many attempts of an endpoint will not run again.
func (s *Service) CountTerminalFailures(endpointID uuid.UUID) (int64, error) {
	return s.repo.CountTerminalFailures(endpointID)
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}

// ============================================================================
// Manual redelivery
// ============================================================================

// QueuedDelivery is the result of a manual redelivery: the source attempt that
// was replayed and the fresh attempt that was queued for it.
type QueuedDelivery struct {
	Source  models.WebhookDelivery
	Attempt models.WebhookDelivery
}

// Redeliver re-sends the stored payload of a delivery as a new attempt.
//
// The new attempt starts a fresh retry budget (attempt number 1) so a manual
// replay is not immediately dead-lettered by the budget the original attempt
// already spent. The source row is left untouched; the audit trail records both.
func (s *Service) Redeliver(deliveryID uuid.UUID, actor string) (*QueuedDelivery, error) {
	source, err := s.repo.GetDeliveryByID(deliveryID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrDeliveryNotFound
		}
		return nil, err
	}

	ep, err := s.repo.GetEndpointByID(source.EndpointID)
	if err != nil || ep == nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrEndpointNotFound
		}
		return nil, err
	}
	if ep.DeletedAt != nil || !ep.IsActive {
		return nil, ErrEndpointInactive
	}

	attempt := newAttempt(*source)
	s.launchDelivery(*ep, &attempt, []byte(attempt.Payload))

	s.auditRedelivery(*ep, *source, attempt, actor, false)

	return &QueuedDelivery{Source: *source, Attempt: attempt}, nil
}

// RedeliverAllFailed queues one new attempt for every event of an endpoint whose
// last attempt failed permanently. Attempts of the same event share a payload, so
// only the newest failure per payload is replayed — otherwise one broken event
// with five attempts would produce five deliveries.
func (s *Service) RedeliverAllFailed(endpointID uuid.UUID, actor string) (int, error) {
	ep, err := s.repo.GetEndpointByID(endpointID)
	if err != nil || ep == nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrEndpointNotFound
		}
		return 0, err
	}
	if ep.DeletedAt != nil || !ep.IsActive {
		return 0, ErrEndpointInactive
	}

	failures, err := s.repo.ListTerminalFailures(endpointID, redeliverBatchLimit)
	if err != nil {
		return 0, err
	}

	seen := make(map[string]struct{}, len(failures))
	queued := 0
	for _, source := range failures {
		if queued >= maxBulkRedeliveries {
			break
		}
		if _, duplicate := seen[source.Payload]; duplicate {
			continue
		}
		seen[source.Payload] = struct{}{}

		attempt := newAttempt(source)
		s.launchDelivery(*ep, &attempt, []byte(attempt.Payload))
		s.auditRedelivery(*ep, source, attempt, actor, true)
		queued++
	}

	return queued, nil
}

// newAttempt builds the delivery row for a manual replay.
func newAttempt(source models.WebhookDelivery) models.WebhookDelivery {
	return models.WebhookDelivery{
		ID:         uuid.New(),
		EndpointID: source.EndpointID,
		AppID:      source.AppID,
		EventType:  source.EventType,
		Payload:    source.Payload,
		Attempt:    1,
	}
}

// auditRedelivery records a WEBHOOK_REDELIVERED activity log entry. Audit failures
// never fail the redelivery itself: the attempt is already queued at that point.
func (s *Service) auditRedelivery(ep models.WebhookEndpoint, source, attempt models.WebhookDelivery, actor string, bulk bool) {
	if actor == "" {
		actor = "unknown"
	}
	details, err := json.Marshal(map[string]interface{}{
		"endpoint_id":         ep.ID.String(),
		"event_type":          ep.EventType,
		"delivery_id":         source.ID.String(),
		"new_delivery_id":     attempt.ID.String(),
		"source_attempt":      source.Attempt,
		"redelivered_attempt": attempt.Attempt,
		"bulk":                bulk,
		"actor":               actor,
	})
	if err != nil {
		log.Printf("[webhook] failed to marshal redelivery audit details for delivery %s: %v", source.ID, err)
		return
	}

	entry := &models.ActivityLog{
		AppID:     ep.AppID,
		EventType: auditEventRedelivered,
		Timestamp: time.Now().UTC(),
		Severity:  auditSeverity,
		Details:   details,
	}
	if actorID, parseErr := uuid.Parse(actor); parseErr == nil {
		entry.UserID = actorID
	}

	if err := s.repo.CreateActivityLog(entry); err != nil {
		log.Printf("[webhook] failed to record redelivery audit for delivery %s: %v", source.ID, err)
	}
}

// ============================================================================
// Event dispatch
// ============================================================================

// Payload is the body sent to webhook consumers.
type Payload struct {
	EventType string          `json:"event_type"`
	AppID     string          `json:"app_id"`
	OrgID     string          `json:"org_id,omitempty"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// Dispatch sends event payloads to all active endpoints registered for (appID, eventType).
// Each delivery is fire-and-forget in a goroutine — the call returns immediately.
func (s *Service) Dispatch(appID uuid.UUID, eventType string, data interface{}) {
	log.Printf("[webhook] Dispatch called: appID=%s eventType=%s", appID, eventType)
	endpoints, err := s.repo.GetActiveEndpointsForEvent(appID, eventType)
	if err != nil {
		log.Printf("[webhook] failed to fetch endpoints for %s/%s: %v", appID, eventType, err)
		return
	}
	if len(endpoints) == 0 {
		log.Printf("[webhook] no active endpoints for %s/%s", appID, eventType)
		return
	}

	dataJSON, err := json.Marshal(data)
	if err != nil {
		log.Printf("[webhook] failed to marshal payload data for %s/%s: %v", appID, eventType, err)
		return
	}

	orgID, _ := s.repo.GetOrganizationIDForApp(appID.String())
	payload := Payload{
		EventType: eventType,
		AppID:     appID.String(),
		OrgID:     orgID,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      dataJSON,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[webhook] failed to marshal full payload for %s/%s: %v", appID, eventType, err)
		return
	}

	log.Printf("[webhook] dispatching %s/%s to %d endpoint(s)", appID, eventType, len(endpoints))

	for i := range endpoints {
		ep := endpoints[i] // copy for goroutine
		go func() {
			d := &models.WebhookDelivery{
				ID:         uuid.New(),
				EndpointID: ep.ID,
				AppID:      appID,
				EventType:  eventType,
				Payload:    string(payloadBytes),
				Attempt:    1,
			}
			s.deliver(ep, d, payloadBytes)
		}()
	}
}

// deliver performs the actual HTTP POST and persists the delivery record.
// A failure schedules the next attempt according to the endpoint's retry policy,
// or marks the delivery as dead-letter when no attempt remains.
func (s *Service) deliver(ep models.WebhookEndpoint, d *models.WebhookDelivery, payloadBytes []byte) {
	log.Printf("[webhook] delivering endpoint=%s url=%s attempt=%d", ep.ID, ep.URL, d.Attempt)

	secret, secretErr := s.endpointSecret(ep)
	if secretErr != nil {
		// Without the key we cannot produce a signature, so retrying would only repeat
		// the same failure. Record it as a dead letter and stop.
		d.ErrorMessage = fmt.Sprintf("cannot sign payload: %v", secretErr)
		d.DeadLetter = true
		s.persistDelivery(d, ep)
		log.Printf("[webhook] refusing to deliver endpoint=%s: %v", ep.ID, secretErr)
		return
	}
	sig := signPayload(secret, payloadBytes)

	policy := endpointPolicy(ep)
	if err := validateWebhookURL(ep.URL); err != nil {
		d.ErrorMessage = fmt.Sprintf("blocked webhook URL: %v", err)
		d.DeadLetter = true
		s.persistDelivery(d, ep)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), policy.Timeout())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(payloadBytes))
	if err != nil {
		d.ErrorMessage = fmt.Sprintf("failed to build request: %v", err)
		applyRetryPolicy(d, policy)
		s.persistDelivery(d, ep)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", "sha256="+sig)
	req.Header.Set("X-Webhook-Event", ep.EventType)
	req.Header.Set("X-Webhook-App-ID", ep.AppID.String())

	start := time.Now()
	resp, err := newWebhookHTTPClient(policy.Timeout()).Do(req)
	d.LatencyMs = time.Since(start).Milliseconds()

	if err != nil {
		d.ErrorMessage = fmt.Sprintf("delivery error: %v", err)
		applyRetryPolicy(d, policy)
		s.persistDelivery(d, ep)
		return
	}
	defer resp.Body.Close()

	d.StatusCode = resp.StatusCode
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	d.ResponseBody = string(body)
	d.Success = resp.StatusCode >= 200 && resp.StatusCode < 300

	if !d.Success {
		applyRetryPolicy(d, policy)
	}

	s.persistDelivery(d, ep)
}

// persistDelivery stores the attempt, records the delivery metrics and logs the outcome.
func (s *Service) persistDelivery(d *models.WebhookDelivery, ep models.WebhookEndpoint) {
	outcome := deliveryOutcome(d)
	metrics.WebhookDeliveryAttemptsTotal.WithLabelValues(outcome).Inc()
	if d.LatencyMs > 0 {
		metrics.WebhookDeliveryLatencySeconds.WithLabelValues(outcome).Observe(float64(d.LatencyMs) / 1000)
	}
	if d.DeadLetter {
		metrics.WebhookDeadLettersTotal.WithLabelValues(deadLetterReason(d, ep)).Inc()
	}

	if err := s.repo.CreateDelivery(d); err != nil {
		log.Printf("[webhook] failed to persist delivery record for endpoint %s (attempt %d, success=%v): %v", ep.ID, d.Attempt, d.Success, err)
		return
	}
	log.Printf("[webhook] saved delivery %s for endpoint %s (attempt %d, status=%d, success=%v, dead_letter=%v)",
		d.ID, ep.ID, d.Attempt, d.StatusCode, d.Success, d.DeadLetter)
}

// deliveryOutcome maps a delivery record onto the metrics outcome label.
func deliveryOutcome(d *models.WebhookDelivery) string {
	switch {
	case d.Success:
		return metrics.OutcomeSuccess
	case strings.HasPrefix(d.ErrorMessage, "cannot sign payload"):
		return metrics.OutcomeSignError
	case d.StatusCode > 0:
		return metrics.OutcomeHTTPError
	default:
		return metrics.OutcomeTransportError
	}
}

// deadLetterReason explains why a delivery will not be retried again.
func deadLetterReason(d *models.WebhookDelivery, ep models.WebhookEndpoint) string {
	if strings.HasPrefix(d.ErrorMessage, "cannot sign payload") {
		return metrics.DeadLetterSignError
	}
	if endpointPolicy(ep).Disabled {
		return metrics.DeadLetterDisabled
	}
	return metrics.DeadLetterExhausted
}

// ============================================================================
// Background retry worker
// ============================================================================

// retryWorker polls the DB every 30s for deliveries that need retrying.
func (s *Service) retryWorker() {
	ticker := time.NewTicker(retryWorkerPoll)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.processRetries()
		}
	}
}

func (s *Service) processRetries() {
	now := time.Now().UTC()
	due := s.samplePendingRetries(now)

	pending, err := s.repo.ClaimPendingRetries(now, now.Add(retryClaimLease), s.workerID, 100)
	if err != nil {
		log.Printf("[webhook] retry worker: failed to claim pending retries: %v", err)
		return
	}
	metrics.WebhookRetryClaimsTotal.Add(float64(len(pending)))
	if due > int64(len(pending)) && due <= 100 {
		metrics.WebhookRetryClaimContentionTotal.Inc()
	}

	for _, d := range pending {
		ep, err := s.repo.GetEndpointByID(d.EndpointID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// Endpoint gone — clear retry so we don't poll it again.
				if clearErr := s.repo.ClearRetrySchedule(d.ID); clearErr != nil {
					log.Printf("[webhook] retry worker: failed to clear retry for delivery %s: %v", d.ID, clearErr)
				}
				continue
			}
			// Transient lookup failure: release the lease and keep the retry schedule.
			log.Printf("[webhook] retry worker: failed to load endpoint for delivery %s: %v", d.ID, err)
			if releaseErr := s.repo.ReleaseRetryClaim(d.ID, s.workerID); releaseErr != nil {
				log.Printf("[webhook] retry worker: failed to release claim for delivery %s: %v", d.ID, releaseErr)
			}
			continue
		}
		if ep == nil || ep.DeletedAt != nil || !ep.IsActive {
			// Endpoint disabled — clear retry so we don't poll it again.
			if clearErr := s.repo.ClearRetrySchedule(d.ID); clearErr != nil {
				log.Printf("[webhook] retry worker: failed to clear retry for delivery %s: %v", d.ID, clearErr)
			}
			continue
		}

		// Clear the old retry schedule (and claim) before re-attempting.
		if clearErr := s.repo.ClearRetrySchedule(d.ID); clearErr != nil {
			log.Printf("[webhook] retry worker: failed to clear retry schedule for delivery %s: %v", d.ID, clearErr)
			if releaseErr := s.repo.ReleaseRetryClaim(d.ID, s.workerID); releaseErr != nil {
				log.Printf("[webhook] retry worker: failed to release claim for delivery %s: %v", d.ID, releaseErr)
			}
			continue
		}

		payloadBytes := []byte(d.Payload)
		next := &models.WebhookDelivery{
			ID:         uuid.New(),
			EndpointID: d.EndpointID,
			AppID:      d.AppID,
			EventType:  d.EventType,
			Payload:    d.Payload,
			Attempt:    d.Attempt + 1,
		}
		s.launchDelivery(*ep, next, payloadBytes)
	}
}

// ============================================================================
// Helpers
// ============================================================================

// generateSecret returns a new random signing secret with the whsec_ prefix.
func generateSecret() (string, error) {
	rawSecret := make([]byte, 32)
	if _, err := rand.Read(rawSecret); err != nil {
		return "", fmt.Errorf("failed to generate webhook secret: %w", err)
	}
	return secretPrefix + hex.EncodeToString(rawSecret), nil
}

// endpointSecret decrypts the signing secret stored for an endpoint.
func (s *Service) endpointSecret(ep models.WebhookEndpoint) (string, error) {
	if len(ep.SecretEnc) == 0 {
		return "", fmt.Errorf("endpoint %s has no encrypted signing secret", ep.ID)
	}
	return s.cipher.Decrypt(ep.SecretEnc, ep.SecretKeyVersion)
}

// signPayload returns the HMAC-SHA256 hex signature of payload using the endpoint secret.
func signPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// isValidEventType checks whether the given event type is in the supported list.
func isValidEventType(eventType string) bool {
	for _, v := range models.ValidEventTypes {
		if v == eventType {
			return true
		}
	}
	return false
}

// samplePendingRetries refreshes the backlog gauge. The worker calls it at startup and
// on every tick, so the number is fresh within one poll interval without any SQL from
// the operator.
func (s *Service) samplePendingRetries(now time.Time) int64 {
	count, err := s.repo.CountPendingRetries(now)
	if err != nil {
		log.Printf("[webhook] retry worker: failed to count pending retries: %v", err)
		return 0
	}
	metrics.WebhookPendingRetries.Set(float64(count))
	return count
}
