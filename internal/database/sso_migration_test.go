package database_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOrganizationSSOMigration applies the v2.1 federation migration to the v1.3 tenancy
// fixture (through v2.0) and verifies the schema and rollback are additive.
func TestOrganizationSSOMigration(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL SSO migration test")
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
		"20261238_add_organization_sso.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name IN ('organization_domains','organization_sso_providers','user_external_identities','organization_sso_policies')`); got != 4 {
		t.Fatalf("SSO tables=%d, want 4", got)
	}
	// Domain is globally unique and policies support an org default plus an app override.
	exec(t, ctx, conn, `
		INSERT INTO organization_domains (organization_id, domain, verification_token)
		VALUES ('00000000-0000-0000-0000-000000000001', 'example.com', 'token');
		INSERT INTO organization_sso_policies (organization_id, app_id, mode)
		VALUES ('00000000-0000-0000-0000-000000000001', NULL, 'optional');
		INSERT INTO organization_sso_policies (organization_id, app_id, mode)
		VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'required');
		INSERT INTO organization_sso_policies (organization_id, app_id, mode)
		VALUES ('00000000-0000-0000-0000-000000000001', '33333333-3333-3333-3333-333333333333', 'optional');
	`)
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM organization_sso_policies`); got != 3 {
		t.Fatalf("policies=%d, want 3", got)
	}
	execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", "20261238_add_organization_sso_rollback.sql"))
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name IN ('organization_domains','organization_sso_providers','user_external_identities','organization_sso_policies')`); got != 0 {
		t.Fatalf("SSO rollback left tables: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM users`); got != 2 {
		t.Fatalf("SSO rollback changed users: %d", got)
	}
}
