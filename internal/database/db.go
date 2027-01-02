package database

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

// ConnectDatabase establishes connection to PostgreSQL database using the log level
// selected by GORM_LOG_LEVEL (silent|error|warn|info, default info).
func ConnectDatabase() {
	ConnectDatabaseWithLogLevel(gormLogLevelFromEnv())
}

// ConnectDatabaseWithLogLevel connects with an explicit GORM log level. CLIs that
// print their own prompts pass logger.Silent so SQL never buries the output.
func ConnectDatabaseWithLogLevel(level logger.LogLevel) {
	poolConfig, poolErr := connectionPoolConfigFromEnv()
	if poolErr != nil {
		log.Fatalf("Invalid database connection pool configuration: %v", poolErr)
	}

	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=UTC",
		os.Getenv("DB_HOST"),
		os.Getenv("DB_USER"),
		os.Getenv("DB_PASSWORD"),
		os.Getenv("DB_NAME"),
		os.Getenv("DB_PORT"),
	)

	newLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags), // io writer
		logger.Config{
			SlowThreshold:             time.Second, // Slow SQL threshold
			LogLevel:                  level,       // Log level
			IgnoreRecordNotFoundError: true,        // Ignore ErrRecordNotFound error for logger
			Colorful:                  true,        // Enable color
		},
	)

	var err error
	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: newLogger,
	})

	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	if sqlDB, sqlErr := DB.DB(); sqlErr != nil {
		log.Fatalf("Failed to access the database connection pool: %v", sqlErr)
	} else {
		applyConnectionPool(sqlDB, poolConfig)
	}
	logConnectionPool(poolConfig)
	log.Println("Database connected successfully!")
}

// ConnectionPoolConfig holds the optional *sql.DB pool limits. A zero value means "keep
// the Go/database-driver default", so an installation that sets nothing behaves exactly as
// before this feature existed: unlimited open connections, two idle.
type ConnectionPoolConfig struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// connectionPoolConfigFromEnv reads DB_MAX_OPEN_CONNS, DB_MAX_IDLE_CONNS,
// DB_CONN_MAX_LIFETIME_MINUTES and DB_CONN_MAX_IDLE_TIME_MINUTES. Empty or zero leaves the
// setting at its default; a negative or non-numeric value is a configuration error (the
// caller refuses to start rather than silently using an unintended limit).
func connectionPoolConfigFromEnv() (ConnectionPoolConfig, error) {
	maxOpen, err := nonNegativeEnvInt("DB_MAX_OPEN_CONNS")
	if err != nil {
		return ConnectionPoolConfig{}, err
	}
	maxIdle, err := nonNegativeEnvInt("DB_MAX_IDLE_CONNS")
	if err != nil {
		return ConnectionPoolConfig{}, err
	}
	lifetimeMinutes, err := nonNegativeEnvInt("DB_CONN_MAX_LIFETIME_MINUTES")
	if err != nil {
		return ConnectionPoolConfig{}, err
	}
	idleMinutes, err := nonNegativeEnvInt("DB_CONN_MAX_IDLE_TIME_MINUTES")
	if err != nil {
		return ConnectionPoolConfig{}, err
	}

	return ConnectionPoolConfig{
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    maxIdle,
		ConnMaxLifetime: time.Duration(lifetimeMinutes) * time.Minute,
		ConnMaxIdleTime: time.Duration(idleMinutes) * time.Minute,
	}, nil
}

func nonNegativeEnvInt(key string) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer, got %q", key, raw)
	}
	return value, nil
}

// applyConnectionPool applies the configured limits. Zero values are skipped so the
// database/sql defaults remain in place.
func applyConnectionPool(db *sql.DB, cfg ConnectionPoolConfig) {
	if db == nil {
		return
	}
	if cfg.MaxOpenConns > 0 {
		db.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime > 0 {
		db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	}
}

// logConnectionPool records the effective limits at startup so an operator can confirm
// what the process is running with (and compare db_connections_in_use against it).
func logConnectionPool(cfg ConnectionPoolConfig) {
	describeInt := func(value int) string {
		if value <= 0 {
			return "default"
		}
		return strconv.Itoa(value)
	}
	describeDuration := func(value time.Duration) string {
		if value <= 0 {
			return "default"
		}
		return value.String()
	}

	log.Printf("[database] connection pool: max_open=%s max_idle=%s conn_max_lifetime=%s conn_max_idle_time=%s",
		describeInt(cfg.MaxOpenConns),
		describeInt(cfg.MaxIdleConns),
		describeDuration(cfg.ConnMaxLifetime),
		describeDuration(cfg.ConnMaxIdleTime),
	)
}

// gormLogLevelFromEnv maps GORM_LOG_LEVEL onto a GORM logger level.
// Unknown or empty values keep the historical Info level.
func gormLogLevelFromEnv() logger.LogLevel {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GORM_LOG_LEVEL"))) {
	case "silent":
		return logger.Silent
	case "error":
		return logger.Error
	case "warn":
		return logger.Warn
	default:
		return logger.Info
	}
}

// MigrateDatabase runs GORM auto-migration for all models
func MigrateDatabase() {
	// AutoMigrate will create tables, missing columns, and missing indexes
	// It will NOT change existing column types or delete unused columns
	// NOTE: For critical migrations (like adding NOT NULL columns to existing tables),
	// use manually applied SQL migrations via scripts/migrate.sh BEFORE running the app.
	err := DB.AutoMigrate(
		&models.Organization{},        // Top-level tenancy/admin boundary (v2.0)
		&models.Tenant{},              // Multi-tenancy root (must precede Application)
		&models.Application{},         // Applications/tenants (referenced by many models)
		&models.OAuthProviderConfig{}, // Per-app OAuth provider credentials
		&models.User{},
		&models.UserAppMembership{}, // Org-level user direct app access (v2.0)
		&models.UserAlias{},         // Merged user-id aliases (v2.0)
		&models.SocialAccount{},
		&models.ActivityLog{},
		&models.SchemaMigration{},         // Migration tracking table
		&models.AdminAccount{},            // Admin GUI accounts
		&models.AdminOrgMembership{},      // Org-scoped admin memberships (v2.0)
		&models.Team{},                    // Org-level teams (v2.0)
		&models.TeamMember{},              // Team memberships (v2.0)
		&models.TeamRole{},                // Team application role grants (v2.0)
		&models.SCIMToken{},               // Organisation-scoped SCIM bearer tokens (v2.0)
		&models.AISettings{},              // Deployment-wide AI provider settings (v2.0)
		&models.OrganizationAISettings{},  // Per-organisation AI settings and budgets (v2.2)
		&models.AssistantConversation{},   // Admin AI chat conversations (v2.0)
		&models.AssistantMessage{},        // Admin AI chat messages (v2.0)
		&models.AssistantAction{},         // Admin AI confirmed actions (v2.0)
		&models.OrganizationDomain{},      // DNS-verified organisation domains (v2.1)
		&models.OrganizationSSOProvider{}, // Organisation OIDC/SAML upstream providers (v2.1)
		&models.UserExternalIdentity{},    // External IdP subject → organisation user (v2.1)
		&models.OrganizationSSOPolicy{},   // Organisation/app SSO enforcement policy (v2.1)
		&models.ApiKey{},                  // API keys (admin + per-app)
		&models.SystemSetting{},           // System settings (DB-backed config)
		&models.EmailServerConfig{},       // Per-app SMTP configuration
		&models.EmailType{},               // Email type registry
		&models.EmailTemplate{},           // Email templates (per-app and global)
		&models.EmailSuppression{},        // Per-app suppression list for bounced/complaining addresses
		&models.EmailBounceEvent{},        // Ingested provider/DSN bounce, complaint and drop reports
		&models.Role{},                    // RBAC roles (per-app)
		&models.Permission{},              // RBAC permissions (global)
		&models.UserRole{},                // RBAC user-role assignments
		&models.WebAuthnCredential{},      // WebAuthn/Passkey credentials
		&models.IPRule{},                  // IP-based access rules (per-app)
		&models.ApiKeyUsage{},             // API key daily usage analytics
		&models.WebhookEndpoint{},         // Webhook endpoint registrations
		&models.WebhookDelivery{},         // Webhook delivery history and retry tracking
		&models.OIDCClient{},              // OIDC relying-party clients (per-app)
		&models.OIDCAuthCode{},            // OIDC single-use authorization codes
		&models.SAMLIdPConfig{},           // App-scoped SAML 2.0 IdP configuration (v2.6)
		&models.SAMLServiceProvider{},     // App-scoped SAML service-provider registrations (v2.6)
		&models.AdminExternalIdentity{},   // Admin GUI SSO links to organisation providers (v2.6)
		&models.OrganizationSSOBranding{}, // Per-organisation SSO login branding (v2.6)
		&models.SCIMTarget{},              // Outbound SCIM targets per organisation (v2.7)
		&models.SCIMTargetTeam{},          // Teams that a SCIM target receives (v2.7)
		&models.TrustedDevice{},           // Trusted device tokens for 2FA bypass
		&models.SessionGroup{},            // SSO session groups (cross-app shared auth)
		&models.SessionGroupApp{},         // Join table: app membership in a session group
	)

	if err != nil {
		log.Printf("GORM AutoMigrate Warning: %v. This might be expected if manual SQL migration is pending.", err)
		// We don't Fatalf here because sometimes GORM conflicts with complex manual migrations
		// log.Fatalf("Failed to migrate database: %v", err)
	}

	// The SQL migration creates the default organisation from the default tenant; ensure
	// it also exists on AutoMigrate-only databases so tenant creation with the default
	// organisation id works before any SQL migration is applied.
	defaultOrgID := uuid.MustParse(models.DefaultOrganizationID)
	defaultOrg := models.Organization{
		ID:          defaultOrgID,
		Name:        "Default Organization",
		Description: "Default organization",
	}
	if orgErr := DB.Where("id = ?", defaultOrgID).FirstOrCreate(&defaultOrg).Error; orgErr != nil {
		log.Printf("GORM AutoMigrate Warning: could not ensure default organization: %v", orgErr)
	}

	log.Println("Database migration check completed!")
}
