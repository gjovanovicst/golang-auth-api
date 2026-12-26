package aitools

import (
	"context"
	"errors"
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/admin"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Reader is the read-only data boundary for the assistant tools. Implementations must
// scope every query to organizationID and return raw rows; the tool layer is responsible
// for mapping them onto explicit safe DTOs (secrets never leave the reader unchanged).
type Reader interface {
	ListTenants(ctx context.Context, organizationID uuid.UUID, limit int) ([]models.Tenant, error)
	ListApplications(ctx context.Context, organizationID, tenantID uuid.UUID, limit int) ([]models.Application, error)
	GetApplication(ctx context.Context, organizationID, appID uuid.UUID) (*models.Application, error)
	SearchUsers(ctx context.Context, organizationID uuid.UUID, query string, limit int) ([]models.User, error)
	GetUser(ctx context.Context, organizationID uuid.UUID, idOrEmail string) (*models.User, error)
	ListIPRules(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.IPRule, error)
	ListRoles(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.Role, error)
	ListPermissions(ctx context.Context, limit int) ([]models.Permission, error)
	ListAPIKeys(ctx context.Context, organizationID uuid.UUID, keyType string, limit int) ([]models.ApiKey, error)
	ListOIDCClients(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.OIDCClient, error)
	ListEmailServers(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.EmailServerConfig, error)
	ListSuppressions(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.EmailSuppression, error)
	ListWebhookEndpoints(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.WebhookEndpoint, error)
	ListWebhookDeliveries(ctx context.Context, organizationID uuid.UUID, appID, endpointID *uuid.UUID, limit int) ([]models.WebhookDelivery, error)
	ListActivityLogs(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, eventType, severity string, limit int) ([]models.ActivityLog, error)
	Settings(ctx context.Context, category string) ([]SettingRecord, error)
	SessionSummary(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]SessionSummaryRecord, error)
}

// SettingRecord is a safe resolved setting (non-sensitive only).
type SettingRecord struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Source      string `json:"source"`
	Category    string `json:"category"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// SessionSummaryRecord is a per-application session count without session ids/tokens.
type SessionSummaryRecord struct {
	AppID    string `json:"app_id"`
	AppName  string `json:"app_name"`
	Sessions int    `json:"sessions"`
}

// GormReader implements Reader with direct, org-scoped GORM queries and the settings
// service for safe effective settings.
type GormReader struct {
	DB              *gorm.DB
	SettingsService *admin.SettingsService
}

func NewGormReader(db *gorm.DB, settings *admin.SettingsService) *GormReader {
	return &GormReader{DB: db, SettingsService: settings}
}

func (r *GormReader) orgApps(ctx context.Context, organizationID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.DB.WithContext(ctx).Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("tenants.organization_id = ?", organizationID).
		Pluck("applications.id", &ids).Error
	return ids, err
}

func (r *GormReader) ListTenants(ctx context.Context, organizationID uuid.UUID, limit int) ([]models.Tenant, error) {
	var rows []models.Tenant
	err := r.DB.WithContext(ctx).Where("organization_id = ?", organizationID).
		Order("name ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListApplications(ctx context.Context, organizationID, tenantID uuid.UUID, limit int) ([]models.Application, error) {
	q := r.DB.WithContext(ctx).Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("tenants.organization_id = ?", organizationID)
	if tenantID != uuid.Nil {
		q = q.Where("applications.tenant_id = ?", tenantID)
	}
	var rows []models.Application
	err := q.Select("applications.*").Order("applications.name ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) GetApplication(ctx context.Context, organizationID, appID uuid.UUID) (*models.Application, error) {
	var row models.Application
	err := r.DB.WithContext(ctx).Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).
		Select("applications.*").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *GormReader) SearchUsers(ctx context.Context, organizationID uuid.UUID, query string, limit int) ([]models.User, error) {
	pattern := "%" + query + "%"
	var rows []models.User
	err := r.DB.WithContext(ctx).Where("organization_id = ?", organizationID).
		Where("LOWER(email) LIKE ? OR LOWER(name) LIKE ?", pattern, pattern).
		Order("email ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) GetUser(ctx context.Context, organizationID uuid.UUID, idOrEmail string) (*models.User, error) {
	var row models.User
	q := r.DB.WithContext(ctx).Where("organization_id = ?", organizationID)
	if id, err := uuid.Parse(idOrEmail); err == nil {
		q = q.Where("id = ?", id)
	} else {
		q = q.Where("LOWER(email) = ?", idOrEmail)
	}
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *GormReader) ListIPRules(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.IPRule, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.IPRule{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.IPRule
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListRoles(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.Role, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.Role{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.Role
	err = q.Preload("Permissions").Order("name ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListPermissions(ctx context.Context, limit int) ([]models.Permission, error) {
	var rows []models.Permission
	err := r.DB.WithContext(ctx).Order("resource ASC, action ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListAPIKeys(ctx context.Context, organizationID uuid.UUID, keyType string, limit int) ([]models.ApiKey, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.ApiKey{})
	switch keyType {
	case "admin":
		q = q.Where("key_type = 'admin' AND organization_id = ?", organizationID)
	case "app":
		q = q.Where("key_type = 'app' AND app_id IN ?", appIDs)
	default:
		q = q.Where("(key_type = 'admin' AND organization_id = ?) OR (key_type = 'app' AND app_id IN ?)", organizationID, appIDs)
	}
	var rows []models.ApiKey
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListOIDCClients(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.OIDCClient, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.OIDCClient{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.OIDCClient
	err = q.Order("name ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListEmailServers(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.EmailServerConfig, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.EmailServerConfig{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.EmailServerConfig
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListSuppressions(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.EmailSuppression, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.EmailSuppression{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.EmailSuppression
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListWebhookEndpoints(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]models.WebhookEndpoint, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.WebhookEndpoint{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	var rows []models.WebhookEndpoint
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListWebhookDeliveries(ctx context.Context, organizationID uuid.UUID, appID, endpointID *uuid.UUID, limit int) ([]models.WebhookDelivery, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.WebhookDelivery{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	if endpointID != nil {
		q = q.Where("endpoint_id = ?", *endpointID)
	}
	var rows []models.WebhookDelivery
	err = q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) ListActivityLogs(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, eventType, severity string, limit int) ([]models.ActivityLog, error) {
	appIDs, err := r.orgApps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	q := r.DB.WithContext(ctx).Model(&models.ActivityLog{}).Where("app_id IN ?", appIDs)
	if appID != nil {
		q = q.Where("app_id = ?", *appID)
	}
	if eventType != "" {
		q = q.Where("event_type = ?", eventType)
	}
	if severity != "" {
		q = q.Where("severity = ?", severity)
	}
	var rows []models.ActivityLog
	err = q.Order("timestamp DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *GormReader) Settings(ctx context.Context, category string) ([]SettingRecord, error) {
	if r.SettingsService == nil {
		return nil, errors.New("settings service is not available")
	}
	categories, err := r.SettingsService.ResolveAllByCategory()
	if err != nil {
		return nil, err
	}
	result := make([]SettingRecord, 0)
	for _, cat := range categories {
		if category != "" && cat.Slug != category {
			continue
		}
		result = append(result, safeSettings([]admin.SettingsCategory{cat})...)
	}
	return result, nil
}

func (r *GormReader) SessionSummary(ctx context.Context, organizationID uuid.UUID, appID *uuid.UUID, limit int) ([]SessionSummaryRecord, error) {
	q := r.DB.WithContext(ctx).Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("tenants.organization_id = ?", organizationID)
	if appID != nil {
		q = q.Where("applications.id = ?", *appID)
	}
	var apps []models.Application
	if err := q.Select("applications.id", "applications.name").Order("applications.name ASC").Limit(limit).Find(&apps).Error; err != nil {
		return nil, err
	}
	result := make([]SessionSummaryRecord, 0, len(apps))
	for _, app := range apps {
		count := int64(0)
		if redis.Rdb != nil {
			if n, err := redis.CountAppSessions(app.ID.String()); err == nil {
				count = n
			}
		}
		result = append(result, SessionSummaryRecord{AppID: app.ID.String(), AppName: app.Name, Sessions: int(count)})
	}
	return result, nil
}

// Compile-time check.
var _ Reader = (*GormReader)(nil)

// FormatLimit clamps a requested row limit.
func FormatLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 50 {
		return 50
	}
	return limit
}

// parseOptionalAppID parses an optional UUID argument, returning nil for an empty value.
func parseOptionalAppID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid app_id")
	}
	return &id, nil
}
