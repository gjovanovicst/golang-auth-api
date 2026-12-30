package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryForwardMigrationHasRollback guards the migration naming/recovery contract
// without needing a database: every forward .sql file must have a _rollback.sql sibling,
// and every rollback must belong to a forward migration.
func TestEveryForwardMigrationHasRollback(t *testing.T) {
	migrationsDir := filepath.Join("..", "..", "migrations")
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		t.Fatalf("read migrations directory: %v", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, "_rollback.sql") {
			forward := strings.TrimSuffix(name, "_rollback.sql") + ".sql"
			if _, err := os.Stat(filepath.Join(migrationsDir, forward)); err != nil {
				t.Errorf("rollback %s has no forward migration %s: %v", name, forward, err)
			}
			continue
		}

		rollback := strings.TrimSuffix(name, ".sql") + "_rollback.sql"
		info, err := os.Stat(filepath.Join(migrationsDir, rollback))
		if err != nil {
			t.Errorf("forward migration %s has no rollback migration %s: %v", name, rollback, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("rollback migration %s is empty", rollback)
		}
	}
}
