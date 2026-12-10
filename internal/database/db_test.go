package database

import (
	"testing"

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
