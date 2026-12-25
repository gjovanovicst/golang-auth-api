package admin

import (
	"time"

	appRedis "github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"gorm.io/gorm"
)

// DashboardStats holds aggregate counts for the admin dashboard.
type DashboardStats struct {
	TotalUsers         int64
	ActiveUsers        int64
	InactiveUsers      int64
	TotalTenants       int64
	TotalApps          int64
	RecentEventsCount  int64 // activity logs in last 24 hours
	ActiveSessions     int64 // active user sessions across all apps
	TrustedDeviceCount int64 // active (non-expired) trusted devices
	VerifiedPhoneCount int64 // users with phone_verified = true
}

// DashboardService provides aggregated data for the admin dashboard.
// It uses *gorm.DB directly because it queries across multiple domains
// (users, tenants, apps, activity logs) and dedicated repo methods
// would add unnecessary indirection for simple COUNT queries.
type DashboardService struct {
	db *gorm.DB
}

// NewDashboardService creates a new DashboardService.
func NewDashboardService(db *gorm.DB) *DashboardService {
	return &DashboardService{db: db}
}

// GetStats returns aggregate counts for the dashboard stat cards. When organizationID is
// non-empty, all counts are scoped to that organization.
func (s *DashboardService) GetStats(organizationID string) (*DashboardStats, error) {
	stats := &DashboardStats{}

	scopedUsers := func() *gorm.DB {
		q := s.db.Model(&models.User{})
		if organizationID != "" {
			q = q.Joins("JOIN applications ON applications.id = users.app_id").
				Joins("JOIN tenants ON tenants.id = applications.tenant_id").
				Where("tenants.organization_id = ?", organizationID)
		}
		return q
	}

	// Count total users
	if err := scopedUsers().Count(&stats.TotalUsers).Error; err != nil {
		return nil, err
	}

	// Count active users
	if err := scopedUsers().Where("users.is_active = ?", true).Count(&stats.ActiveUsers).Error; err != nil {
		return nil, err
	}

	// Count inactive users
	stats.InactiveUsers = stats.TotalUsers - stats.ActiveUsers

	// Count total tenants
	tenantQuery := s.db.Model(&models.Tenant{})
	if organizationID != "" {
		tenantQuery = tenantQuery.Where("organization_id = ?", organizationID)
	}
	if err := tenantQuery.Count(&stats.TotalTenants).Error; err != nil {
		return nil, err
	}

	// Count total applications
	appQuery := s.db.Model(&models.Application{})
	if organizationID != "" {
		appQuery = appQuery.Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := appQuery.Count(&stats.TotalApps).Error; err != nil {
		return nil, err
	}

	// Count activity logs in the last 24 hours
	since := time.Now().Add(-24 * time.Hour)
	logQuery := s.db.Model(&models.ActivityLog{}).Where("activity_logs.timestamp >= ?", since)
	if organizationID != "" {
		logQuery = logQuery.Joins("JOIN applications ON applications.id = activity_logs.app_id").
			Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := logQuery.Count(&stats.RecentEventsCount).Error; err != nil {
		return nil, err
	}

	// Count active sessions across the organization's apps (from Redis)
	var appIDs []string
	sessionAppQuery := s.db.Model(&models.Application{})
	if organizationID != "" {
		sessionAppQuery = sessionAppQuery.Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := sessionAppQuery.Pluck("applications.id", &appIDs).Error; err != nil {
		return nil, err
	}
	for _, appID := range appIDs {
		count, err := appRedis.CountAppSessions(appID)
		if err != nil {
			continue // Don't fail dashboard if Redis is unavailable
		}
		stats.ActiveSessions += count
	}

	// Count active (non-expired) trusted devices
	deviceQuery := s.db.Table("trusted_devices").
		Where("trusted_devices.expires_at > ?", time.Now().UTC())
	if organizationID != "" {
		deviceQuery = deviceQuery.
			Joins("JOIN users ON users.id = trusted_devices.user_id").
			Joins("JOIN applications ON applications.id = users.app_id").
			Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := deviceQuery.Count(&stats.TrustedDeviceCount).Error; err != nil {
		// Non-fatal: table may not exist yet on first startup
		stats.TrustedDeviceCount = 0
	}

	// Count users with verified phone numbers
	if err := scopedUsers().
		Where("users.phone_verified = ?", true).
		Count(&stats.VerifiedPhoneCount).Error; err != nil {
		stats.VerifiedPhoneCount = 0
	}

	return stats, nil
}

// GetRecentActivity returns the most recent activity log entries, optionally scoped to one
// organization.
func (s *DashboardService) GetRecentActivity(limit int, organizationID string) ([]models.ActivityLog, error) {
	var logs []models.ActivityLog
	query := s.db.Model(&models.ActivityLog{}).
		Select("activity_logs.*")
	if organizationID != "" {
		query = query.Joins("JOIN applications ON applications.id = activity_logs.app_id").
			Joins("JOIN tenants ON tenants.id = applications.tenant_id").
			Where("tenants.organization_id = ?", organizationID)
	}
	if err := query.Order("activity_logs.timestamp desc").Limit(limit).Find(&logs).Error; err != nil {
		return nil, err
	}
	return logs, nil
}
