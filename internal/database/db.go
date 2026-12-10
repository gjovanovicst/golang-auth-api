package database

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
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

	log.Println("Database connected successfully!")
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
		&models.Tenant{},              // Multi-tenancy root (must precede Application)
		&models.Application{},         // Applications/tenants (referenced by many models)
		&models.OAuthProviderConfig{}, // Per-app OAuth provider credentials
		&models.User{},
		&models.SocialAccount{},
		&models.ActivityLog{},
		&models.SchemaMigration{},    // Migration tracking table
		&models.AdminAccount{},       // Admin GUI accounts
		&models.ApiKey{},             // API keys (admin + per-app)
		&models.SystemSetting{},      // System settings (DB-backed config)
		&models.EmailServerConfig{},  // Per-app SMTP configuration
		&models.EmailType{},          // Email type registry
		&models.EmailTemplate{},      // Email templates (per-app and global)
		&models.EmailSuppression{},   // Per-app suppression list for bounced/complaining addresses
		&models.Role{},               // RBAC roles (per-app)
		&models.Permission{},         // RBAC permissions (global)
		&models.UserRole{},           // RBAC user-role assignments
		&models.WebAuthnCredential{}, // WebAuthn/Passkey credentials
		&models.IPRule{},             // IP-based access rules (per-app)
		&models.ApiKeyUsage{},        // API key daily usage analytics
		&models.WebhookEndpoint{},    // Webhook endpoint registrations
		&models.WebhookDelivery{},    // Webhook delivery history and retry tracking
		&models.OIDCClient{},         // OIDC relying-party clients (per-app)
		&models.OIDCAuthCode{},       // OIDC single-use authorization codes
		&models.TrustedDevice{},      // Trusted device tokens for 2FA bypass
		&models.SessionGroup{},       // SSO session groups (cross-app shared auth)
		&models.SessionGroupApp{},    // Join table: app membership in a session group
	)

	if err != nil {
		log.Printf("GORM AutoMigrate Warning: %v. This might be expected if manual SQL migration is pending.", err)
		// We don't Fatalf here because sometimes GORM conflicts with complex manual migrations
		// log.Fatalf("Failed to migrate database: %v", err)
	}

	log.Println("Database migration check completed!")
}
