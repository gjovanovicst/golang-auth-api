package webhook

import (
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repository handles all database operations for webhook endpoints and deliveries.
type Repository struct {
	db *gorm.DB
}

// NewRepository creates a new webhook repository.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// ============================================================================
// Endpoint operations
// ============================================================================

// GetOrganizationIDForApp resolves the organisation of an application for payload
// metadata. Returns an empty string when the app has no organisation.
func (r *Repository) GetOrganizationIDForApp(appID string) (string, error) {
	var organizationID string
	err := r.db.Raw(`SELECT t.organization_id
		FROM applications a JOIN tenants t ON t.id = a.tenant_id
		WHERE a.id = ?`, appID).Scan(&organizationID).Error
	return organizationID, err
}

// CreateEndpoint persists a new webhook endpoint.
func (r *Repository) CreateEndpoint(ep *models.WebhookEndpoint) error {
	return r.db.Create(ep).Error
}

// GetEndpointByID returns a webhook endpoint by its primary key.
func (r *Repository) GetEndpointByID(id uuid.UUID) (*models.WebhookEndpoint, error) {
	var ep models.WebhookEndpoint
	if err := r.db.Where("id = ? AND deleted_at IS NULL", id).First(&ep).Error; err != nil {
		return nil, err
	}
	return &ep, nil
}

// GetEndpointByAppAndEvent returns the endpoint for a specific (appID, eventType) pair.
func (r *Repository) GetEndpointByAppAndEvent(appID uuid.UUID, eventType string) (*models.WebhookEndpoint, error) {
	var ep models.WebhookEndpoint
	if err := r.db.Where("app_id = ? AND event_type = ? AND deleted_at IS NULL", appID, eventType).First(&ep).Error; err != nil {
		return nil, err
	}
	return &ep, nil
}

// ListEndpointsByApp returns all (non-deleted) webhook endpoints for an application.
func (r *Repository) ListEndpointsByApp(appID uuid.UUID, page, pageSize int) ([]models.WebhookEndpoint, int64, error) {
	var endpoints []models.WebhookEndpoint
	var total int64

	query := r.db.Model(&models.WebhookEndpoint{}).Where("app_id = ? AND deleted_at IS NULL", appID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if err := query.Order("created_at DESC").Offset(offset).Limit(pageSize).Find(&endpoints).Error; err != nil {
		return nil, 0, err
	}
	return endpoints, total, nil
}

// ListAllEndpoints returns all non-deleted webhook endpoints (admin use).
func (r *Repository) ListAllEndpoints(page, pageSize int) ([]models.WebhookEndpoint, int64, error) {
	var endpoints []models.WebhookEndpoint
	var total int64

	query := r.db.Model(&models.WebhookEndpoint{}).Where("deleted_at IS NULL")
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if err := query.Order("created_at DESC").Offset(offset).Limit(pageSize).Find(&endpoints).Error; err != nil {
		return nil, 0, err
	}
	return endpoints, total, nil
}

// ListAllEndpointsInOrganization returns all non-deleted webhook endpoints, optionally
// scoped to an organization's applications (admin use).
func (r *Repository) ListAllEndpointsInOrganization(page, pageSize int, organizationID string) ([]models.WebhookEndpoint, int64, error) {
	var endpoints []models.WebhookEndpoint
	var total int64

	query := r.db.Model(&models.WebhookEndpoint{}).Where("webhook_endpoints.deleted_at IS NULL")
	if organizationID != "" {
		query = query.Joins("JOIN applications ON applications.id = webhook_endpoints.app_id").
			Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if err := query.Order("webhook_endpoints.created_at DESC").Offset(offset).Limit(pageSize).Find(&endpoints).Error; err != nil {
		return nil, 0, err
	}
	return endpoints, total, nil
}

// AppBelongsToOrganization reports whether an application belongs to the organization.
func (r *Repository) AppBelongsToOrganization(appID, organizationID string) (bool, error) {
	var count int64
	err := r.db.Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// EndpointBelongsToOrganization reports whether a webhook endpoint's application belongs
// to the organization.
func (r *Repository) EndpointBelongsToOrganization(endpointID, organizationID string) (bool, error) {
	var count int64
	err := r.db.Model(&models.WebhookEndpoint{}).
		Joins("JOIN applications ON applications.id = webhook_endpoints.app_id").
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("webhook_endpoints.id = ? AND tenants.organization_id = ? AND webhook_endpoints.deleted_at IS NULL", endpointID, organizationID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// DeliveryBelongsToOrganization reports whether a delivery's application belongs to the
// organization.
func (r *Repository) DeliveryBelongsToOrganization(deliveryID, organizationID string) (bool, error) {
	var count int64
	err := r.db.Model(&models.WebhookDelivery{}).
		Joins("JOIN applications ON applications.id = webhook_deliveries.app_id").
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("webhook_deliveries.id = ? AND tenants.organization_id = ?", deliveryID, organizationID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// GetActiveEndpointsForEvent returns all active (non-deleted, is_active=true) endpoints
// for a given appID and eventType. Used by the dispatch path.
func (r *Repository) GetActiveEndpointsForEvent(appID uuid.UUID, eventType string) ([]models.WebhookEndpoint, error) {
	var endpoints []models.WebhookEndpoint
	if err := r.db.Where("app_id = ? AND event_type = ? AND is_active = true AND deleted_at IS NULL", appID, eventType).
		Find(&endpoints).Error; err != nil {
		return nil, err
	}
	return endpoints, nil
}

// UpdateEndpointActive sets the is_active flag on an endpoint.
func (r *Repository) UpdateEndpointActive(id uuid.UUID, isActive bool) error {
	return r.db.Model(&models.WebhookEndpoint{}).Where("id = ?", id).Update("is_active", isActive).Error
}

// SoftDeleteEndpoint sets deleted_at on an endpoint.
func (r *Repository) SoftDeleteEndpoint(id uuid.UUID) error {
	now := time.Now().UTC()
	return r.db.Model(&models.WebhookEndpoint{}).Where("id = ?", id).Update("deleted_at", now).Error
}

// ListEndpointsWithPlaintextSecret returns every endpoint whose signing secret has not
// been migrated to encrypted storage yet. Soft-deleted rows are included on purpose: a
// backup of the table must not leak their secrets either.
func (r *Repository) ListEndpointsWithPlaintextSecret() ([]models.WebhookEndpoint, error) {
	var endpoints []models.WebhookEndpoint
	err := r.db.
		Where("secret <> '' AND (secret_enc IS NULL OR length(secret_enc) = 0)").
		Find(&endpoints).Error
	return endpoints, err
}

// CountPlaintextEndpoints returns how many endpoints still store a legacy plaintext secret.
func (r *Repository) CountPlaintextEndpoints() (int64, error) {
	var total int64
	err := r.db.Model(&models.WebhookEndpoint{}).
		Where("secret <> '' AND (secret_enc IS NULL OR length(secret_enc) = 0)").
		Count(&total).Error
	return total, err
}

// CountEncryptedEndpoints returns how many endpoints already store an encrypted secret.
func (r *Repository) CountEncryptedEndpoints() (int64, error) {
	var total int64
	err := r.db.Model(&models.WebhookEndpoint{}).
		Where("secret_enc IS NOT NULL AND length(secret_enc) > 0").
		Count(&total).Error
	return total, err
}

// SetEndpointSecret stores the encrypted secret and clears the legacy plaintext column
// in the same statement, so a row is never left with both representations.
func (r *Repository) SetEndpointSecret(id uuid.UUID, encrypted []byte, keyVersion int16) error {
	return r.db.Model(&models.WebhookEndpoint{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"secret_enc":         encrypted,
			"secret_key_version": keyVersion,
			"secret":             "",
		}).Error
}

// ============================================================================
// Delivery operations
// ============================================================================

// CreateDelivery persists a delivery record.
func (r *Repository) CreateDelivery(d *models.WebhookDelivery) error {
	return r.db.Create(d).Error
}

// GetDeliveryByID returns a single delivery attempt by primary key.
func (r *Repository) GetDeliveryByID(id uuid.UUID) (*models.WebhookDelivery, error) {
	var delivery models.WebhookDelivery
	if err := r.db.First(&delivery, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &delivery, nil
}

// ListDeliveries returns delivery attempts matching the filter, newest first.
func (r *Repository) ListDeliveries(filter DeliveryFilter, page, pageSize int) ([]models.WebhookDelivery, int64, error) {
	var deliveries []models.WebhookDelivery
	var total int64

	countQuery := filter.apply(r.db.Model(&models.WebhookDelivery{}))
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	dataQuery := filter.apply(r.db.Model(&models.WebhookDelivery{}))
	if err := dataQuery.Order("created_at DESC").Offset(offset).Limit(pageSize).Find(&deliveries).Error; err != nil {
		return nil, 0, err
	}

	return deliveries, total, nil
}

// ListTerminalFailures returns failed attempts that will not run again: dead letters
// and failures that never got a retry scheduled. Results are newest first so the
// caller can keep the latest payload for each event.
func (r *Repository) ListTerminalFailures(endpointID uuid.UUID, limit int) ([]models.WebhookDelivery, error) {
	var deliveries []models.WebhookDelivery
	if err := r.db.
		Where("endpoint_id = ? AND success = ? AND (dead_letter = ? OR next_retry_at IS NULL)", endpointID, false, true).
		Order("created_at DESC").
		Limit(limit).
		Find(&deliveries).Error; err != nil {
		return nil, err
	}
	return deliveries, nil
}

// CountTerminalFailures counts the attempts that will not run again for an endpoint.
func (r *Repository) CountTerminalFailures(endpointID uuid.UUID) (int64, error) {
	var total int64
	err := r.db.Model(&models.WebhookDelivery{}).
		Where("endpoint_id = ? AND success = ? AND (dead_letter = ? OR next_retry_at IS NULL)", endpointID, false, true).
		Count(&total).Error
	return total, err
}

// CreateActivityLog persists an audit trail entry.
func (r *Repository) CreateActivityLog(entry *models.ActivityLog) error {
	return r.db.Create(entry).Error
}

// ClaimPendingRetries atomically leases due retry rows to one worker. The transaction
// locks candidate rows with SKIP LOCKED before updating the lease, so two replicas
// polling at the same time cannot select the same row. Rows whose lease expired are
// reclaimable.
func (r *Repository) ClaimPendingRetries(now, leaseUntil time.Time, owner string, limit int) ([]models.WebhookDelivery, error) {
	var deliveries []models.WebhookDelivery
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("success = false AND dead_letter = false AND next_retry_at IS NOT NULL AND next_retry_at <= ?", now).
			Where("claimed_until IS NULL OR claimed_until <= ?", now).
			Order("next_retry_at ASC").
			Limit(limit).
			Find(&deliveries).Error; err != nil {
			return err
		}
		if len(deliveries) == 0 {
			return nil
		}

		ids := make([]uuid.UUID, len(deliveries))
		for i := range deliveries {
			ids[i] = deliveries[i].ID
		}
		if err := tx.Model(&models.WebhookDelivery{}).
			Where("id IN ?", ids).
			Updates(map[string]interface{}{
				"claimed_by":    owner,
				"claimed_until": leaseUntil,
			}).Error; err != nil {
			return err
		}
		lease := leaseUntil
		for i := range deliveries {
			deliveries[i].ClaimedBy = owner
			deliveries[i].ClaimedUntil = &lease
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deliveries, nil
}

// ReleaseRetryClaim releases one worker's claim without changing the retry schedule.
func (r *Repository) ReleaseRetryClaim(id uuid.UUID, owner string) error {
	return r.db.Model(&models.WebhookDelivery{}).
		Where("id = ? AND claimed_by = ?", id, owner).
		Updates(map[string]interface{}{
			"claimed_by":    nil,
			"claimed_until": nil,
		}).Error
}

// ClearRetrySchedule nullifies next_retry_at and releases any claim (used after retries
// are exhausted, on success, or when an endpoint is gone/disabled).
func (r *Repository) ClearRetrySchedule(id uuid.UUID) error {
	return r.db.Model(&models.WebhookDelivery{}).Where("id = ?", id).
		Updates(map[string]interface{}{
			"next_retry_at": nil,
			"claimed_by":    nil,
			"claimed_until": nil,
		}).Error
}

// DistinctSecretKeyVersions returns every key version present in stored ciphertext.
func (r *Repository) DistinctSecretKeyVersions() ([]int16, error) {
	var versions []int16
	if err := r.db.Model(&models.WebhookEndpoint{}).
		Where("secret_enc IS NOT NULL AND length(secret_enc) > 0").
		Distinct().
		Pluck("secret_key_version", &versions).Error; err != nil {
		return nil, err
	}
	return versions, nil
}

// ListEndpointsByKeyVersion returns the endpoints whose secret was written with a given
// key version. Soft-deleted rows are included so their ciphertext can be migrated too.
func (r *Repository) ListEndpointsByKeyVersion(version int16) ([]models.WebhookEndpoint, error) {
	var endpoints []models.WebhookEndpoint
	err := r.db.
		Where("secret_enc IS NOT NULL AND length(secret_enc) > 0 AND secret_key_version = ?", version).
		Find(&endpoints).Error
	return endpoints, err
}

// UpdateEndpointSecretEncryption rewrites one row's ciphertext and key version.
func (r *Repository) UpdateEndpointSecretEncryption(id uuid.UUID, encrypted []byte, keyVersion int16) error {
	return r.db.Model(&models.WebhookEndpoint{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"secret_enc":         encrypted,
			"secret_key_version": keyVersion,
		}).Error
}

// CountPendingRetries returns the number of deliveries with a retry scheduled. It powers
// the webhook_pending_retries gauge and is a straight COUNT, not the batch the worker
// processes.
func (r *Repository) CountPendingRetries(now time.Time) (int64, error) {
	var total int64
	err := r.db.Model(&models.WebhookDelivery{}).
		Where("success = false AND dead_letter = false AND next_retry_at IS NOT NULL AND next_retry_at <= ?", now).
		Count(&total).Error
	return total, err
}
