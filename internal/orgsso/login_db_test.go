package orgsso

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
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestResolveIdentityJITAndLinking(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL JIT identity test")
	}
	ctx := context.Background()
	conn, dbName, admin, dsn := newSSOTestDB(t, ctx)
	defer func() {
		_ = conn.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = admin.Close(ctx)
	}()
	execSSOFile(t, ctx, conn, filepath.Join("..", "database", "testdata", "v1_3_tenancy_fixture.sql"))
	for _, migration := range []string{
		"20261227_add_organizations.sql",
		"20261228_add_admin_key_org_scope.sql",
		"20261229_add_teams.sql",
		"20261230_org_user_identity_foundation.sql",
		"20261231_org_user_identity.sql",
		"20261238_add_organization_sso.sql",
	} {
		execSSOFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defaultOrg := uuid.MustParse(models.DefaultOrganizationID)
	defaultApp := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	now := time.Now().UTC()
	provider := &models.OrganizationSSOProvider{
		ID: uuid.New(), OrganizationID: defaultOrg, Kind: KindOIDC, Name: "Test IdP",
		Enabled: true, JITEnabled: true, AllowedEmailDomains: encodeStrings([]string{"example.com"}),
		OIDCScopes: encodeStrings([]string{"openid", "profile", "email"}),
	}
	if err := db.Create(provider).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.OrganizationDomain{
		OrganizationID: defaultOrg, Domain: "example.com", VerificationToken: "token", VerifiedAt: &now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	login := &LoginService{DB: db, Config: &Service{Store: NewGormStore(db)}}

	// New identity: JIT creates the org user, direct app membership and external link.
	newUserID, err := login.resolveIdentity(provider, defaultApp, "jit@example.com", "subject-jit", map[string]interface{}{"name": "JIT User"})
	if err != nil {
		t.Fatal(err)
	}
	var jitUser models.User
	if err := db.First(&jitUser, "id = ?", newUserID).Error; err != nil {
		t.Fatal(err)
	}
	if jitUser.OrganizationID != defaultOrg || !jitUser.EmailVerified || !jitUser.IsActive || jitUser.PasswordHash != "" {
		t.Fatalf("unexpected JIT user: %+v", jitUser)
	}
	var membershipCount int64
	db.Model(&models.UserAppMembership{}).Where("user_id = ? AND app_id = ?", newUserID, defaultApp).Count(&membershipCount)
	if membershipCount != 1 {
		t.Fatalf("JIT app memberships=%d, want 1", membershipCount)
	}
	var link models.UserExternalIdentity
	if err := db.Where("provider_id = ? AND subject = ?", provider.ID, "subject-jit").First(&link).Error; err != nil || link.UserID != newUserID {
		t.Fatalf("JIT external link=(%+v,%v)", link, err)
	}

	// Existing identity: link the organisation user by verified email without changing it.
	existing, err := login.resolveIdentity(provider, defaultApp, "user@example.com", "subject-existing", map[string]interface{}{"name": "Ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if existing == newUserID {
		t.Fatal("existing user was merged with the JIT user")
	}
	var existingLink models.UserExternalIdentity
	if err := db.Where("provider_id = ? AND subject = ?", provider.ID, "subject-existing").First(&existingLink).Error; err != nil {
		t.Fatal(err)
	}
	if existingLink.UserID != existing {
		t.Fatalf("existing link user=%s, want %s", existingLink.UserID, existing)
	}

	// JIT disabled: unknown identity must fail closed and create nothing.
	noJIT := *provider
	noJIT.Name = "No JIT"
	noJIT.JITEnabled = false
	if _, err := login.resolveIdentity(&noJIT, defaultApp, "nojit@example.com", "subject-nojit", map[string]interface{}{}); err == nil {
		t.Fatal("JIT-disabled unknown identity was provisioned")
	}
	var missing int64
	db.Model(&models.User{}).Where("organization_id = ? AND lower(email) = ?", defaultOrg, "nojit@example.com").Count(&missing)
	if missing != 0 {
		t.Fatalf("JIT-disabled created %d user(s)", missing)
	}
}

func newSSOTestDB(t *testing.T, ctx context.Context) (*pgx.Conn, string, *pgx.Conn, string) {
	t.Helper()
	admin := connectSSOTestDB(t, ctx, "postgres")
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_sso_test_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create SSO test database: %v", err)
	}
	conn := connectSSOTestDB(t, ctx, dbName)
	dsn := ssoTestDSN(dbName)
	return conn, dbName, admin, dsn
}

func connectSSOTestDB(t *testing.T, ctx context.Context, database string) *pgx.Conn {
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
		t.Fatal(err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func ssoTestDSN(database string) string {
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
	return u.String()
}

func execSSOFile(t *testing.T, ctx context.Context, conn *pgx.Conn, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(data)); err != nil {
		t.Fatalf("execute %s: %v", path, err)
	}
}
