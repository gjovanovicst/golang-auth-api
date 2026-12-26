package database_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestTenancyMigrationFromV13Fixture applies the v2.0 tenancy migrations to a v1.3 fixture
// database and verifies ownership, identity merging and reference remapping. It uses a
// temporary PostgreSQL database (CI provides one) and skips when DB_HOST is not set.
func TestTenancyMigrationFromV13Fixture(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL tenancy migration test")
	}
	ctx := context.Background()
	admin := connectMigrationDB(t, ctx, "postgres")
	var randBytes [8]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_migration_" + hex.EncodeToString(randBytes[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		t.Fatalf("create migration test database: %v", err)
	}
	defer func() {
		_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = admin.Close(ctx)
	}()

	conn := connectMigrationDB(t, ctx, dbName)
	defer conn.Close(ctx)

	execFile(t, ctx, conn, filepath.Join("testdata", "v1_3_tenancy_fixture.sql"))
	for _, migration := range []string{
		"20261227_add_organizations.sql",
		"20261228_add_admin_key_org_scope.sql",
		"20261229_add_teams.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	// A team is a v2 table (created by 20261229), so seed it before the identity switch.
	exec(t, ctx, conn, `
		INSERT INTO teams (id, organization_id, name) VALUES
			('a0000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'Default Team');
		INSERT INTO team_members (team_id, user_id) VALUES
			('a0000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002');
		INSERT INTO team_roles (team_id, app_id, role_id) VALUES
			('a0000000-0000-0000-0000-000000000001', '33333333-3333-3333-3333-333333333333', '40000000-0000-0000-0000-000000000002');
	`)
	for _, migration := range []string{
		"20261230_org_user_identity_foundation.sql",
		"20261231_org_user_identity.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}

	// Organisations: default tenant keeps the deterministic id; the second gets a new one.
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM organizations`); got != 2 {
		t.Fatalf("organizations=%d, want 2", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT organization_id::text FROM tenants WHERE id = '00000000-0000-0000-0000-000000000001'`); got != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("default tenant organization=%s", got)
	}
	secondOrg := scalarString(t, ctx, conn, `SELECT organization_id::text FROM tenants WHERE id = '11111111-1111-1111-1111-111111111111'`)
	if secondOrg == "" || secondOrg == "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("second tenant organization=%q", secondOrg)
	}
	if got := scalarString(t, ctx, conn, `SELECT name FROM organizations WHERE id = '00000000-0000-0000-0000-000000000001'`); got != "Default Organization" {
		t.Fatalf("default organization name=%q", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM applications`); got != 3 {
		t.Fatalf("applications=%d, want 3", got)
	}

	// Existing admins become super-admins; existing admin/app keys keep their global/app scope.
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM admin_accounts WHERE is_super_admin`); got != 1 {
		t.Fatalf("super admins=%d, want 1", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM api_keys WHERE organization_id IS NULL`); got != 2 {
		t.Fatalf("unbound API keys=%d, want 2", got)
	}

	// Duplicate identity inside the default organisation was merged into the earliest row.
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM users`); got != 2 {
		t.Fatalf("users after merge=%d, want 2 (canonical default-org identity + other org)", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT email FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`); got != "user@example.com" {
		t.Fatalf("canonical email=%q", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM users WHERE id = '10000000-0000-0000-0000-000000000002'`); got != 0 {
		t.Fatalf("merged duplicate still present: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM users WHERE id = '10000000-0000-0000-0000-000000000003'`); got != 1 {
		t.Fatalf("other-organisation same-email user was merged: %d", got)
	}
	canonicalOrg := scalarString(t, ctx, conn, `SELECT organization_id::text FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`)
	otherOrgUser := scalarString(t, ctx, conn, `SELECT organization_id::text FROM users WHERE id = '10000000-0000-0000-0000-000000000003'`)
	if canonicalOrg != "00000000-0000-0000-0000-000000000001" || otherOrgUser == canonicalOrg {
		t.Fatalf("user organisations canonical=%s other=%s", canonicalOrg, otherOrgUser)
	}
	if got := scalarString(t, ctx, conn, `SELECT name FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`); got != "Alice" {
		t.Fatalf("canonical name=%q, want Alice", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT backup_email FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`); got != "backup@example.com" {
		t.Fatalf("canonical backup_email=%q", got)
	}
	password := scalarString(t, ctx, conn, `SELECT password_hash FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`)
	if !strings.HasPrefix(password, "!") || password == "hashA" || password == "hashB" {
		t.Fatalf("merged differing hashes did not force a reset: %q", password)
	}
	if got := scalarString(t, ctx, conn, `SELECT two_fa_method || ':' || two_fa_secret FROM users WHERE id = '10000000-0000-0000-0000-000000000001'`); got != "totp:secretB" {
		t.Fatalf("2FA was not copied from the duplicate: %q", got)
	}

	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM user_aliases WHERE old_user_id = '10000000-0000-0000-0000-000000000002' AND canonical_user_id = '10000000-0000-0000-0000-000000000001'`); got != 1 {
		t.Fatalf("alias for merged user=%d, want 1", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM user_app_memberships WHERE user_id = '10000000-0000-0000-0000-000000000001'`); got != 2 {
		t.Fatalf("canonical memberships=%d, want 2 (both apps)", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM user_roles WHERE user_id = '10000000-0000-0000-0000-000000000001' AND role_id = '40000000-0000-0000-0000-000000000002'`); got != 1 {
		t.Fatalf("role grant was not remapped: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM team_members WHERE team_id = 'a0000000-0000-0000-0000-000000000001' AND user_id = '10000000-0000-0000-0000-000000000001'`); got != 1 {
		t.Fatalf("team membership was not remapped: %d", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT user_id::text FROM social_accounts WHERE id = '50000000-0000-0000-0000-000000000001'`); got != "10000000-0000-0000-0000-000000000001" {
		t.Fatalf("social account user=%s", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT user_id::text FROM trusted_devices WHERE id = '70000000-0000-0000-0000-000000000001'`); got != "10000000-0000-0000-0000-000000000001" {
		t.Fatalf("trusted device user=%s", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT user_id::text FROM web_authn_credentials WHERE id = '60000000-0000-0000-0000-000000000001'`); got != "10000000-0000-0000-0000-000000000001" {
		t.Fatalf("passkey user=%s", got)
	}
	if got := scalarString(t, ctx, conn, `SELECT user_id::text FROM o_id_c_auth_codes WHERE id = '80000000-0000-0000-0000-000000000001'`); got != "10000000-0000-0000-0000-000000000001" {
		t.Fatalf("OIDC auth code user=%s", got)
	}

	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'users' AND column_name = 'app_id'`); got != 0 {
		t.Fatalf("users.app_id still exists")
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM pg_indexes WHERE tablename = 'users' AND indexname = 'idx_users_org_email'`); got != 1 {
		t.Fatalf("unique org email index missing")
	}
}

func TestTenancyAdditiveMigrationsRollback(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL tenancy rollback test")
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
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	for _, rollback := range []string{
		"20261230_org_user_identity_foundation_rollback.sql",
		"20261229_add_teams_rollback.sql",
		"20261228_add_admin_key_org_scope_rollback.sql",
		"20261227_add_organizations_rollback.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", rollback))
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name IN ('organizations','admin_org_memberships','teams','team_members','team_roles','user_app_memberships','user_aliases')`); got != 0 {
		t.Fatalf("rollback left tenancy tables behind: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM information_schema.columns WHERE (table_name = 'tenants' AND column_name = 'organization_id') OR (table_name = 'users' AND column_name = 'organization_id') OR (table_name = 'api_keys' AND column_name = 'organization_id') OR (table_name = 'admin_accounts' AND column_name = 'is_super_admin')`); got != 0 {
		t.Fatalf("rollback left tenancy columns behind: %d", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM tenants`); got != 2 {
		t.Fatalf("tenants after rollback=%d, want 2", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM applications`); got != 3 {
		t.Fatalf("applications after rollback=%d, want 3", got)
	}
	if got := scalarInt(t, ctx, conn, `SELECT COUNT(*) FROM users`); got != 3 {
		t.Fatalf("users after foundation rollback=%d, want 3 (identity merge not applied)", got)
	}
}

func createMigrationDB(t *testing.T, ctx context.Context) (string, *pgx.Conn) {
	t.Helper()
	admin := connectMigrationDB(t, ctx, "postgres")
	var randBytes [8]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_migration_" + hex.EncodeToString(randBytes[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create migration test database: %v", err)
	}
	return dbName, admin
}

func dropMigrationDB(t *testing.T, ctx context.Context, admin *pgx.Conn, dbName string) {
	t.Helper()
	_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
	_ = admin.Close(ctx)
}

func connectMigrationDB(t *testing.T, ctx context.Context, database string) *pgx.Conn {
	t.Helper()
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	if pass != "" {
		u.User = url.UserPassword(user, pass)
	} else {
		u.User = url.User(user)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		t.Fatalf("parse migration database config: %v", err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL database %s: %v", database, err)
	}
	return conn
}

func execFile(t *testing.T, ctx context.Context, conn *pgx.Conn, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	exec(t, ctx, conn, string(data))
}

func exec(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("execute SQL: %v", err)
	}
}

func scalarInt(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string, args ...any) int {
	t.Helper()
	var value int
	if err := conn.QueryRow(ctx, sql, args...).Scan(&value); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return value
}

func scalarString(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string, args ...any) string {
	t.Helper()
	var value string
	if err := conn.QueryRow(ctx, sql, args...).Scan(&value); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return value
}
