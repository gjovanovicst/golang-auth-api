package oidc

import (
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Repository handles all OIDC-related database operations.
type Repository struct {
	DB *gorm.DB
}

// NewRepository constructs a new OIDC Repository.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{DB: db}
}

// AppBelongsToOrganization reports whether an application belongs to a tenant of the
// organization.
func (r *Repository) AppBelongsToOrganization(appID, organizationID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// ─── Application ───────────────────────────────────────────────────────────────

// GetOrganizationIDForApp resolves the organisation via app -> tenant.
func (r *Repository) GetOrganizationIDForApp(appID string) (string, error) {
	var organizationIDStr string
	if err := r.DB.Raw(`SELECT t.organization_id
		FROM applications a JOIN tenants t ON t.id = a.tenant_id
		WHERE a.id = ?`, appID).Scan(&organizationIDStr).Error; err != nil {
		return "", err
	}
	return organizationIDStr, nil
}

// GetApplication fetches an Application by UUID.
func (r *Repository) GetApplication(appID uuid.UUID) (*models.Application, error) {
	var app models.Application
	err := r.DB.Where("id = ?", appID).First(&app).Error
	return &app, err
}

// SaveRSAPrivateKey persists the PEM-encoded RSA private key for an application.
func (r *Repository) SaveRSAPrivateKey(appID uuid.UUID, pemKey string) error {
	return r.DB.Model(&models.Application{}).
		Where("id = ?", appID).
		Update("oidc_rsa_private_key", pemKey).Error
}

// SaveRotatedSigningKey stores the new private key together with the rotation state: the
// new kid, the previous public key under its old kid, and when to retire it.
func (r *Repository) SaveRotatedSigningKey(appID uuid.UUID, privatePEM, currentKeyID, previousPublicPEM, previousKeyID string, retireAt time.Time) error {
	return r.DB.Model(&models.Application{}).
		Where("id = ?", appID).
		Updates(map[string]interface{}{
			"oidc_rsa_private_key":        privatePEM,
			"oidc_current_key_id":         currentKeyID,
			"oidc_previous_public_key":    previousPublicPEM,
			"oidc_previous_key_id":        previousKeyID,
			"oidc_previous_key_retire_at": retireAt,
		}).Error
}

// AllClientIDs returns every client_id currently in use, across all applications. The
// importer uses it to report conflicts instead of overwriting a client silently.
func (r *Repository) AllClientIDs() (map[string]bool, error) {
	var ids []string
	if err := r.DB.Model(&models.OIDCClient{}).Pluck("client_id", &ids).Error; err != nil {
		return nil, err
	}
	used := make(map[string]bool, len(ids))
	for _, id := range ids {
		used[id] = true
	}
	return used, nil
}

// ─── OIDCClient CRUD ────────────────────────────────────────────────────────────

// CreateClient inserts a new OIDCClient.
func (r *Repository) CreateClient(client *models.OIDCClient) error {
	return r.DB.Create(client).Error
}

// GetClientByID fetches an OIDCClient by its primary key UUID.
func (r *Repository) GetClientByID(id uuid.UUID) (*models.OIDCClient, error) {
	var c models.OIDCClient
	err := r.DB.Where("id = ?", id).First(&c).Error
	return &c, err
}

// GetClientByClientID fetches an OIDCClient by its public client_id string.
func (r *Repository) GetClientByClientID(clientID string) (*models.OIDCClient, error) {
	var c models.OIDCClient
	err := r.DB.Where("client_id = ?", clientID).First(&c).Error
	return &c, err
}

// ListClientsByApp returns all OIDC clients registered for a given application.
func (r *Repository) ListClientsByApp(appID uuid.UUID) ([]models.OIDCClient, error) {
	var clients []models.OIDCClient
	err := r.DB.Where("app_id = ?", appID).Order("created_at ASC").Find(&clients).Error
	return clients, err
}

// UpdateClient persists changes to an OIDCClient.
func (r *Repository) UpdateClient(client *models.OIDCClient) error {
	return r.DB.Save(client).Error
}

// DeleteClient hard-deletes an OIDCClient by UUID.
func (r *Repository) DeleteClient(id uuid.UUID) error {
	return r.DB.Where("id = ?", id).Delete(&models.OIDCClient{}).Error
}

// ─── OIDCAuthCode ──────────────────────────────────────────────────────────────

// CreateAuthCode inserts a new authorization code record.
func (r *Repository) CreateAuthCode(code *models.OIDCAuthCode) error {
	return r.DB.Create(code).Error
}

// GetAuthCode fetches a single authorization code by its code string.
func (r *Repository) GetAuthCode(code string) (*models.OIDCAuthCode, error) {
	var ac models.OIDCAuthCode
	err := r.DB.Where("code = ?", code).First(&ac).Error
	return &ac, err
}

// MarkAuthCodeUsed marks an authorization code as used (prevents replay).
func (r *Repository) MarkAuthCodeUsed(id uuid.UUID) error {
	return r.DB.Model(&models.OIDCAuthCode{}).
		Where("id = ?", id).
		Update("used", true).Error
}

// DeleteExpiredAuthCodes removes all expired authorization codes.
// Call periodically to keep the table small.
func (r *Repository) DeleteExpiredAuthCodes() error {
	return r.DB.Where("expires_at < ?", time.Now()).Delete(&models.OIDCAuthCode{}).Error
}

// ─── User lookup (needed by service layer) ─────────────────────────────────────

// GetUserByID fetches a User by UUID string.
func (r *Repository) GetUserByID(id string) (*models.User, error) {
	var u models.User
	err := r.DB.Where("id = ?", id).First(&u).Error
	return &u, err
}

// GetUserByEmail resolves an organisation identity in the app's organisation and requires
// effective application access.
func (r *Repository) GetUserByEmail(appID, email string) (*models.User, error) {
	var organizationIDStr string
	if err := r.DB.Raw(`SELECT t.organization_id
		FROM applications a JOIN tenants t ON t.id = a.tenant_id
		WHERE a.id = ?`, appID).Scan(&organizationIDStr).Error; err != nil {
		return nil, err
	}
	var u models.User
	if err := r.DB.Where("organization_id = ? AND lower(email) = lower(?)", organizationIDStr, email).
		First(&u).Error; err != nil {
		return &u, err
	}
	hasAccess, err := r.UserHasAppAccess(u.ID.String(), appID)
	if err != nil {
		return &u, err
	}
	if !hasAccess {
		return &u, gorm.ErrRecordNotFound
	}
	return &u, nil
}

// UserHasAppAccess reports whether a user has direct membership or team-derived access.
func (r *Repository) UserHasAppAccess(userID, appID string) (bool, error) {
	var direct int64
	if err := r.DB.Model(&models.UserAppMembership{}).
		Where("user_id = ? AND app_id = ?", userID, appID).Count(&direct).Error; err != nil {
		return false, err
	}
	if direct > 0 {
		return true, nil
	}
	var team int64
	err := r.DB.Table("team_members").
		Joins("JOIN team_roles ON team_roles.team_id = team_members.team_id").
		Joins("JOIN roles ON roles.id = team_roles.role_id AND roles.app_id = team_roles.app_id").
		Where("team_members.user_id = ? AND team_roles.app_id = ?", userID, appID).
		Count(&team).Error
	return team > 0, err
}
