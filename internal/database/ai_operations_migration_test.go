package database_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAIOperationsMigration applies the additive v2.2 migration after the v2.0/v2.1
// schema and verifies the new table/columns and rollback leave existing AI data alone.
func TestAIOperationsMigration(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL AI operations migration test")
	}
	ctx := context.Background()
	dbName, admin := createMigrationDB(t, ctx)
	defer dropMigrationDB(t, ctx, admin, dbName)
	conn := connectMigrationDB(t, ctx, dbName)
	defer conn.Close(ctx)

	execFile(t, ctx, conn, filepath.Join("testdata", "v1_3_tenancy_fixture.sql"))
	for _, migration := range []string{
		"20261227_add_organizations.sql",
		"20261228_add_admin_key_org_scope.sql",
		"20261229_add_teams.sql",
		"20261230_org_user_identity_foundation.sql",
		"20261231_org_user_identity.sql",
		"20261235_add_ai_settings.sql",
		"20261236_add_assistant_conversations.sql",
		"20261237_add_assistant_actions.sql",
		"20261238_add_organization_sso.sql",
		"20261239_add_ai_operations.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name='organization_ai_settings'`); got != 1 {
		t.Fatalf("organization_ai_settings tables=%d, want 1", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name='assistant_messages' AND column_name IN ('provider','model','usage_source')`); got != 3 {
		t.Fatalf("assistant usage columns=%d, want 3", got)
	}
	exec(t, ctx, conn, `INSERT INTO organization_ai_settings (organization_id, enabled, mode, daily_token_budget) VALUES ('00000000-0000-0000-0000-000000000001', true, 'byo', 500)`)

	execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", "20261239_add_ai_operations_rollback.sql"))
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name='organization_ai_settings'`); got != 0 {
		t.Fatalf("AI operations rollback left organization_ai_settings rows: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name='assistant_messages' AND column_name IN ('provider','model','usage_source')`); got != 0 {
		t.Fatalf("AI operations rollback left usage columns: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name IN ('ai_settings','assistant_conversations','assistant_messages','assistant_actions')`); got != 4 {
		t.Fatalf("AI operations rollback removed existing AI tables: %d", got)
	}
}
