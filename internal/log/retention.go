package log

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gjovanovicst/auth_api/internal/config"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// AuditRetentionSettingKey is the system_settings row holding the global retention
	// preset in days. When it is absent, the per-severity defaults from configuration
	// apply, so upgrading does not change the retention of existing installations.
	AuditRetentionSettingKey = "AUDIT_RETENTION_DAYS"
	// DefaultAuditRetentionDays is used when no setting and no fallback is available.
	DefaultAuditRetentionDays = 90
	// MaxAuditRetentionDays caps a preset or per-application override.
	MaxAuditRetentionDays = 3650
	// EventRetentionUpdated is the activity-log event recorded for a retention change.
	EventRetentionUpdated = "RETENTION_UPDATED"

	auditRetentionCategory = "log_retention"
	retentionCacheTTL      = 60 * time.Second
)

// retention cache: one lookup covers the global setting and every per-application
// override, so writing a log row does not run two queries per event. The cache is
// invalidated explicitly when a retention value is saved and expires after a minute
// otherwise (so a direct SQL change is picked up without a restart).
var retentionCache struct {
	sync.RWMutex
	loadedAt time.Time
	global   *int
	apps     map[uuid.UUID]int
}

// InvalidateRetentionCache makes the next resolution re-read the database. Call it after
// changing the global setting or an application override.
func InvalidateRetentionCache() {
	retentionCache.Lock()
	retentionCache.loadedAt = time.Time{}
	retentionCache.Unlock()
}

// ParseAuditRetentionDays validates a retention value: 1..MaxAuditRetentionDays.
func ParseAuditRetentionDays(raw string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < 1 || value > MaxAuditRetentionDays {
		return 0, fmt.Errorf("retention must be between 1 and %d days", MaxAuditRetentionDays)
	}
	return value, nil
}

// ResolveRetentionDays applies the precedence: per-application override, global preset,
// then the caller's fallback (the severity-based default from configuration).
func ResolveRetentionDays(appOverride *int, global *int, fallback int) int {
	if appOverride != nil && *appOverride > 0 {
		return *appOverride
	}
	if global != nil && *global > 0 {
		return *global
	}
	if fallback > 0 {
		return fallback
	}
	return DefaultAuditRetentionDays
}

func copyIntPtr(v *int) *int {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

// loadRetention returns the global preset and the per-application overrides, reading
// through the cache.
func loadRetention(db *gorm.DB) (*int, map[uuid.UUID]int, error) {
	if db == nil {
		return nil, nil, errors.New("log: nil database")
	}

	retentionCache.RLock()
	if retentionCache.apps != nil && time.Since(retentionCache.loadedAt) < retentionCacheTTL {
		global := copyIntPtr(retentionCache.global)
		apps := make(map[uuid.UUID]int, len(retentionCache.apps))
		for id, days := range retentionCache.apps {
			apps[id] = days
		}
		retentionCache.RUnlock()
		return global, apps, nil
	}
	retentionCache.RUnlock()

	var global *int
	var setting models.SystemSetting
	err := db.Where("key = ?", AuditRetentionSettingKey).Take(&setting).Error
	switch {
	case err == nil:
		if parsed, parseErr := ParseAuditRetentionDays(setting.Value); parseErr == nil {
			global = &parsed
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
	default:
		return nil, nil, err
	}

	type appRetentionRow struct {
		ID                 uuid.UUID
		AuditRetentionDays *int
	}
	var rows []appRetentionRow
	if err := db.Model(&models.Application{}).
		Select("id", "audit_retention_days").
		Where("audit_retention_days IS NOT NULL").
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}

	apps := make(map[uuid.UUID]int, len(rows))
	for _, row := range rows {
		if row.AuditRetentionDays != nil {
			apps[row.ID] = *row.AuditRetentionDays
		}
	}

	retentionCache.Lock()
	retentionCache.loadedAt = time.Now()
	retentionCache.global = copyIntPtr(global)
	retentionCache.apps = apps
	retentionCache.Unlock()

	return global, apps, nil
}

// EffectiveRetentionDays returns how many days a new activity-log row of appID should be
// kept. It never fails: on a database error it uses the severity fallback.
func EffectiveRetentionDays(db *gorm.DB, appID uuid.UUID, fallback int) int {
	if db == nil {
		return ResolveRetentionDays(nil, nil, fallback)
	}
	global, apps, err := loadRetention(db)
	if err != nil {
		return ResolveRetentionDays(nil, nil, fallback)
	}

	var override *int
	if days, ok := apps[appID]; ok {
		value := days
		override = &value
	}
	return ResolveRetentionDays(override, global, fallback)
}

// GlobalAuditRetentionDays returns the current global preset, or nil when none is set
// (severity-based defaults apply then).
func GlobalAuditRetentionDays(db *gorm.DB) *int {
	global, _, err := loadRetention(db)
	if err != nil {
		return nil
	}
	return global
}

// severityRetention returns the configured per-severity defaults, used for "no preset".
func severityRetention() (critical, important, informational int) {
	cfg := config.GetLoggingConfig()
	return cfg.GetRetentionDays(config.SeverityCritical),
		cfg.GetRetentionDays(config.SeverityImportant),
		cfg.GetRetentionDays(config.SeverityInformational)
}

// UpdateRetentionForScope recomputes expires_at for existing rows. With a nil appID the
// scope is every application that has no per-application override (the global preset's
// scope); with an appID the scope is that application's rows. A days value of 0 or less
// means "no preset": the row's expires_at is rebuilt from its severity's default.
func UpdateRetentionForScope(db *gorm.DB, appID *uuid.UUID, days int) (int64, error) {
	if db == nil {
		return 0, errors.New("log: nil database")
	}

	sql, args := retentionUpdateSQL(appID, days)
	result := db.Exec(sql, args...)
	return result.RowsAffected, result.Error
}

// retentionUpdateSQL builds the scoped UPDATE and its arguments. It is separate from the
// execution so the scope predicates can be asserted without a database.
//
// Global scope excludes applications that have their own override: their rows follow the
// override, not the preset. The severity CASE keeps "no preset" meaning the existing
// per-severity defaults.
func retentionUpdateSQL(appID *uuid.UUID, days int) (string, []interface{}) {
	where := "app_id NOT IN (SELECT id FROM applications WHERE audit_retention_days IS NOT NULL)"
	whereArgs := []interface{}{}

	if appID != nil {
		where = "app_id = ?"
		whereArgs = append(whereArgs, *appID)
	}

	if days > 0 {
		args := append([]interface{}{days}, whereArgs...)
		return "UPDATE activity_logs SET expires_at = timestamp + make_interval(days => ?) WHERE " + where, args
	}

	critical, important, informational := severityRetention()
	args := append([]interface{}{critical, important, informational}, whereArgs...)
	// The casts are required: without them PostgreSQL infers the CASE expression as
	// text and make_interval(days => text) does not exist.
	return "UPDATE activity_logs SET expires_at = timestamp + make_interval(days => CASE severity WHEN 'CRITICAL' THEN CAST(? AS integer) WHEN 'IMPORTANT' THEN CAST(? AS integer) ELSE CAST(? AS integer) END) WHERE " + where, args
}

// SaveGlobalAuditRetention stores the global preset (days <= 0 deletes it, returning the
// installation to severity defaults), recomputes the affected rows and returns the old
// and new global policy (0 = severity defaults). Cache is invalidated first so the
// row update and audit entry see the new policy.
func SaveGlobalAuditRetention(db *gorm.DB, days int) (oldDays int, newDays int, err error) {
	if db == nil {
		return 0, 0, errors.New("log: nil database")
	}
	if days < 0 || days > MaxAuditRetentionDays {
		return 0, 0, fmt.Errorf("retention must be between 1 and %d days", MaxAuditRetentionDays)
	}

	if global := GlobalAuditRetentionDays(db); global != nil {
		oldDays = *global
	}

	if days == 0 {
		if err := db.Where("key = ?", AuditRetentionSettingKey).Delete(&models.SystemSetting{}).Error; err != nil {
			return 0, 0, err
		}
	} else {
		setting := models.SystemSetting{
			Key:      AuditRetentionSettingKey,
			Value:    strconv.Itoa(days),
			Category: auditRetentionCategory,
		}
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "category", "updated_at"}),
		}).Create(&setting).Error; err != nil {
			return 0, 0, err
		}
	}

	InvalidateRetentionCache()

	if _, err := UpdateRetentionForScope(db, nil, days); err != nil {
		return 0, 0, err
	}

	return oldDays, days, nil
}

// SaveAppAuditRetention stores (or clears, when days is nil) the per-application override,
// recomputes the application's rows and returns the old and new policy for that scope
// (0 = severity defaults).
func SaveAppAuditRetention(db *gorm.DB, appID uuid.UUID, days *int) (oldDays int, newDays int, err error) {
	if db == nil {
		return 0, 0, errors.New("log: nil database")
	}
	if days != nil && (*days < 1 || *days > MaxAuditRetentionDays) {
		return 0, 0, fmt.Errorf("retention must be between 1 and %d days", MaxAuditRetentionDays)
	}

	global, apps, err := loadRetention(db)
	if err != nil {
		return 0, 0, err
	}

	if existing, ok := apps[appID]; ok {
		oldDays = existing
	} else if global != nil {
		oldDays = *global
	}

	if err := db.Model(&models.Application{}).
		Where("id = ?", appID).
		UpdateColumn("audit_retention_days", days).Error; err != nil {
		return 0, 0, err
	}

	InvalidateRetentionCache()

	if days != nil {
		newDays = *days
	} else if global != nil {
		newDays = *global
	}

	if _, err := UpdateRetentionForScope(db, &appID, newDays); err != nil {
		return 0, 0, err
	}

	return oldDays, newDays, nil
}

// LogRetentionUpdated writes the audit entry for a retention change. It is asynchronous
// like every other activity log; no-op when the log service is not initialised.
func LogRetentionUpdated(appID uuid.UUID, scope string, oldDays, newDays int, actor, ipAddress, userAgent string) {
	service := GetLogService()
	if service == nil {
		return
	}
	service.LogActivity(appID, uuid.Nil, EventRetentionUpdated, ipAddress, userAgent, map[string]interface{}{
		"scope":      scope,
		"old_days":   oldDays,
		"new_days":   newDays,
		"changed_by": actor,
	})
}
