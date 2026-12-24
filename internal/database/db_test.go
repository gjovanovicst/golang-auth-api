package database

import (
	"database/sql"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm/logger"
)

func TestGormLogLevelFromEnv(t *testing.T) {
	cases := map[string]logger.LogLevel{
		"":         logger.Info,
		"info":     logger.Info,
		"INFO":     logger.Info,
		"silent":   logger.Silent,
		"  error ": logger.Error,
		"warn":     logger.Warn,
		"nonsense": logger.Info,
	}

	for value, want := range cases {
		t.Run("value="+value, func(t *testing.T) {
			t.Setenv("GORM_LOG_LEVEL", value)
			if got := gormLogLevelFromEnv(); got != want {
				t.Fatalf("GORM_LOG_LEVEL=%q: got %v, want %v", value, got, want)
			}
		})
	}
}

func TestConnectionPoolConfigFromEnvDefaultsToZero(t *testing.T) {
	t.Setenv("DB_MAX_OPEN_CONNS", "")
	t.Setenv("DB_MAX_IDLE_CONNS", "")
	t.Setenv("DB_CONN_MAX_LIFETIME_MINUTES", "")
	t.Setenv("DB_CONN_MAX_IDLE_TIME_MINUTES", "")

	cfg, err := connectionPoolConfigFromEnv()
	if err != nil {
		t.Fatalf("empty configuration must be valid: %v", err)
	}
	if cfg != (ConnectionPoolConfig{}) {
		t.Fatalf("empty configuration must keep the defaults, got %+v", cfg)
	}
}

func TestConnectionPoolConfigFromEnvParsesValues(t *testing.T) {
	t.Setenv("DB_MAX_OPEN_CONNS", "25")
	t.Setenv("DB_MAX_IDLE_CONNS", " 5 ")
	t.Setenv("DB_CONN_MAX_LIFETIME_MINUTES", "30")
	t.Setenv("DB_CONN_MAX_IDLE_TIME_MINUTES", "10")

	cfg, err := connectionPoolConfigFromEnv()
	if err != nil {
		t.Fatalf("valid configuration rejected: %v", err)
	}
	if cfg.MaxOpenConns != 25 || cfg.MaxIdleConns != 5 {
		t.Fatalf("connection counts: %+v", cfg)
	}
	if cfg.ConnMaxLifetime != 30*time.Minute || cfg.ConnMaxIdleTime != 10*time.Minute {
		t.Fatalf("durations: %+v", cfg)
	}
}

func TestConnectionPoolConfigFromEnvZeroDisablesLimit(t *testing.T) {
	t.Setenv("DB_MAX_OPEN_CONNS", "0")
	t.Setenv("DB_MAX_IDLE_CONNS", "0")
	t.Setenv("DB_CONN_MAX_LIFETIME_MINUTES", "0")
	t.Setenv("DB_CONN_MAX_IDLE_TIME_MINUTES", "0")

	cfg, err := connectionPoolConfigFromEnv()
	if err != nil {
		t.Fatalf("zero values must be accepted: %v", err)
	}
	if cfg != (ConnectionPoolConfig{}) {
		t.Fatalf("zero must mean default, got %+v", cfg)
	}
}

func TestConnectionPoolConfigFromEnvRejectsInvalidValues(t *testing.T) {
	keys := []string{
		"DB_MAX_OPEN_CONNS",
		"DB_MAX_IDLE_CONNS",
		"DB_CONN_MAX_LIFETIME_MINUTES",
		"DB_CONN_MAX_IDLE_TIME_MINUTES",
	}
	invalidValues := []string{"abc", "-1", "1.5", "25s"}

	for _, key := range keys {
		for _, value := range invalidValues {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv(key, value)
				if _, err := connectionPoolConfigFromEnv(); err == nil {
					t.Fatalf("%s=%q must be rejected", key, value)
				}
			})
		}
	}
}

func TestApplyConnectionPool(t *testing.T) {
	open := func() *sql.DB {
		db, err := sql.Open("pgx", "postgres://user:pass@127.0.0.1:1/none?sslmode=disable")
		if err != nil {
			t.Fatalf("sql.Open: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}

	configured := open()
	applyConnectionPool(configured, ConnectionPoolConfig{
		MaxOpenConns:    25,
		MaxIdleConns:    5,
		ConnMaxLifetime: 30 * time.Minute,
		ConnMaxIdleTime: 10 * time.Minute,
	})
	if got := configured.Stats().MaxOpenConnections; got != 25 {
		t.Fatalf("MaxOpenConnections: got %d, want 25", got)
	}

	// Zero values must not change the database/sql defaults (unlimited open connections).
	untouched := open()
	applyConnectionPool(untouched, ConnectionPoolConfig{})
	if got := untouched.Stats().MaxOpenConnections; got != 0 {
		t.Fatalf("default MaxOpenConnections: got %d, want 0 (unlimited)", got)
	}
}
