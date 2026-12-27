package scim

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	goredis "github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func assertSCIMStatus(t *testing.T, err error, status int, scimType string) {
	t.Helper()
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != status || apiErr.SCIMType != scimType {
		t.Fatalf("error=%#v, want status=%d scimType=%q", err, status, scimType)
	}
}

func TestSCIMCrossOrgDuplicateSoftDeleteAndAccessRevocation(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping SCIM PostgreSQL integration test")
	}
	ctx := context.Background()
	conn, dbName, admin, dsn := newSCIMTestDB(t, ctx)
	defer func() {
		_ = conn.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = admin.Close(ctx)
	}()
	execSCIMFile(t, ctx, conn, filepath.Join("..", "database", "testdata", "v1_3_tenancy_fixture.sql"))
	for _, migration := range []string{
		"20261227_add_organizations.sql",
		"20261228_add_admin_key_org_scope.sql",
		"20261229_add_teams.sql",
		"20261230_org_user_identity_foundation.sql",
		"20261231_org_user_identity.sql",
		"20261234_add_scim_foundation.sql",
	} {
		execSCIMFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	originalRedis := redis.Rdb
	redis.Rdb = goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", DialTimeout: 10 * time.Millisecond, MaxRetries: 0})
	defer func() { redis.Rdb = originalRedis }()

	service := NewService(NewRepository(db), nil)
	defaultOrg := models.DefaultOrganizationID
	defaultApp := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherOrg := uuid.New()
	if err := db.Create(&models.Organization{ID: otherOrg, Name: "Other Org"}).Error; err != nil {
		t.Fatal(err)
	}

	user, err := service.CreateUser(defaultOrg, UserInput{Email: "Alice@Example.com", DisplayName: "Alice", Active: true}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "alice@example.com" || user.OrganizationID.String() != defaultOrg || !user.IsActive || !user.EmailVerified {
		t.Fatalf("unexpected created user: %+v", user)
	}
	_, err = service.CreateUser(defaultOrg, UserInput{Email: "alice@example.com", Active: true}, "test")
	assertSCIMStatus(t, err, 409, "uniqueness")
	_, err = service.GetUser(otherOrg.String(), user.ID.String())
	assertSCIMStatus(t, err, 404, "")
	_, err = service.GetUser(defaultOrg, user.ID.String())
	if err != nil {
		t.Fatalf("same-org user lookup failed: %v", err)
	}

	// Token scope is bound to the creating organisation.
	token1, secret1, err := service.CreateToken(defaultOrg, "test org1", "test")
	if err != nil {
		t.Fatal(err)
	}
	token2, secret2, err := service.CreateToken(otherOrg.String(), "test org2", "test")
	if err != nil {
		t.Fatal(err)
	}
	authenticated1, err := service.AuthenticateToken(secret1)
	if err != nil || authenticated1.OrganizationID.String() != defaultOrg {
		t.Fatalf("token1 authentication=(%+v,%v)", authenticated1, err)
	}
	authenticated2, err := service.AuthenticateToken(secret2)
	if err != nil || authenticated2.OrganizationID.String() != otherOrg.String() {
		t.Fatalf("token2 authentication=(%+v,%v)", authenticated2, err)
	}
	if _, err := service.Repo.GetTokenByID(token1.ID.String(), otherOrg.String()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-org token lookup err=%v, want record not found", err)
	}
	if _, err := service.Repo.GetTokenByID(token2.ID.String(), defaultOrg); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-org token lookup err=%v, want record not found", err)
	}

	// Soft deletion removes access but retains the row and the userName reservation.
	victim, err := service.CreateUser(defaultOrg, UserInput{Email: "victim@example.com", Active: true}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.UserAppMembership{UserID: victim.ID, AppID: defaultApp, Source: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteUser(defaultOrg, victim.ID.String(), "test"); err != nil {
		t.Fatal(err)
	}
	var stored models.User
	if err := db.First(&stored, "id = ?", victim.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.IsActive {
		t.Fatal("soft-deleted user is still active")
	}
	var membershipCount int64
	db.Model(&models.UserAppMembership{}).Where("user_id = ?", victim.ID).Count(&membershipCount)
	if membershipCount != 0 {
		t.Fatalf("soft-deleted user has %d direct memberships", membershipCount)
	}
	_, err = service.CreateUser(defaultOrg, UserInput{Email: "victim@example.com", Active: true}, "test")
	assertSCIMStatus(t, err, 409, "uniqueness")

	// Access remains when a direct membership or another team role grant still exists.
	accessUser, err := service.CreateUser(defaultOrg, UserInput{Email: "access@example.com", Active: true}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.UserAppMembership{UserID: accessUser.ID, AppID: defaultApp, Source: "test"}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || !has {
		t.Fatalf("direct membership access=(%v,%v)", has, err)
	}
	if err := db.Where("user_id = ? AND app_id = ?", accessUser.ID, defaultApp).Delete(&models.UserAppMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || has {
		t.Fatalf("access after direct removal=(%v,%v)", has, err)
	}
	role := &models.Role{ID: uuid.New(), AppID: defaultApp, Name: "SCIM test role"}
	if err := db.Create(role).Error; err != nil {
		t.Fatal(err)
	}
	team := &models.Team{OrganizationID: uuid.MustParse(defaultOrg), Name: "SCIM Team One"}
	if err := db.Create(team).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamMember{TeamID: team.ID, UserID: accessUser.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamRole{TeamID: team.ID, AppID: defaultApp, RoleID: role.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || !has {
		t.Fatalf("team access=(%v,%v)", has, err)
	}
	// Removing the group member leaves no access path; direct membership was already gone.
	if err := db.Where("team_id = ? AND user_id = ?", team.ID, accessUser.ID).Delete(&models.TeamMember{}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || has {
		t.Fatalf("access after team removal=(%v,%v)", has, err)
	}
	// A second team role grant keeps access alive after the first team loses the member.
	team2 := &models.Team{OrganizationID: uuid.MustParse(defaultOrg), Name: "SCIM Team Two"}
	if err := db.Create(team2).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamMember{TeamID: team2.ID, UserID: accessUser.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.TeamRole{TeamID: team2.ID, AppID: defaultApp, RoleID: role.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || !has {
		t.Fatalf("second-team access=(%v,%v)", has, err)
	}
	if err := db.Where("team_id = ? AND user_id = ?", team2.ID, accessUser.ID).Delete(&models.TeamMember{}).Error; err != nil {
		t.Fatal(err)
	}
	if has, err := service.Repo.UserHasApplicationAccess(accessUser.ID.String(), defaultApp.String()); err != nil || has {
		t.Fatalf("access after last-team removal=(%v,%v)", has, err)
	}

	// Cross-org group ids remain 404.
	foreignTeam, err := service.CreateTeam(otherOrg.String(), "Foreign Team", "", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.GetTeam(defaultOrg, foreignTeam.ID.String())
	assertSCIMStatus(t, err, 404, "")
}

func newSCIMTestDB(t *testing.T, ctx context.Context) (*pgx.Conn, string, *pgx.Conn, string) {
	t.Helper()
	admin := connectSCIMTestDB(t, ctx, "postgres")
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_scim_test_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create SCIM test database: %v", err)
	}
	conn := connectSCIMTestDB(t, ctx, dbName)
	return conn, dbName, admin, scimTestDSN(dbName)
}

func connectSCIMTestDB(t *testing.T, ctx context.Context, database string) *pgx.Conn {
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

func scimTestDSN(database string) string {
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

func execSCIMFile(t *testing.T, ctx context.Context, conn *pgx.Conn, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(data)); err != nil {
		t.Fatalf("execute %s: %v", path, err)
	}
}
