package provisioning

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	dsn := url.URL{
		Scheme: "postgres", Host: os.Getenv("DB_HOST") + ":" + port, Path: "/" + name, RawQuery: "sslmode=disable",
		User: url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")),
	}
	db, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

// newTestDB creates a database with the real migration on top of the tables it refers to.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL provisioning test")
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	name := "auth_provisioning_test_" + hex.EncodeToString(random[:])
	admin := openTestDB(t, "postgres")
	if err := admin.Exec(`CREATE DATABASE "` + name + `"`).Error; err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, name)
	t.Cleanup(func() {
		closeDB(db)
		admin.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`)
		closeDB(admin)
	})
	if err := db.AutoMigrate(&models.Organization{}, &models.Tenant{}, &models.Application{}, &models.Team{}); err != nil {
		t.Fatal(err)
	}
	runMigration(t, db, "20261244_add_scim_targets.sql")
	return db
}

func runMigration(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	sql, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(string(sql)); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func testKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func testCipher(t *testing.T) *webhook.Cipher {
	t.Helper()
	cipher, err := webhook.NewCipher(testKey(1))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

type fixture struct{ org, app, team uuid.UUID }

func newFixture(t *testing.T, db *gorm.DB, name string) fixture {
	t.Helper()
	f := fixture{uuid.New(), uuid.New(), uuid.New()}
	tenant := uuid.New()
	for _, row := range []interface{}{
		&models.Organization{ID: f.org, Name: name},
		&models.Tenant{ID: tenant, OrganizationID: f.org, Name: name},
		&models.Application{ID: f.app, TenantID: tenant, Name: name + " app"},
		&models.Team{ID: f.team, OrganizationID: f.org, Name: name + " team"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func ptr[T any](value T) *T { return &value }

func (f fixture) input(name string) TargetInput {
	return TargetInput{
		Name: &name, BaseURL: ptr("https://scim.example.com/v2/"), Credential: ptr("first-token"),
		ApplicationID: ptr(f.app.String()), TeamIDs: &[]string{f.team.String()},
	}
}

func wantInputError(t *testing.T, err error, text string) {
	t.Helper()
	var inputErr *InputError
	if !errors.As(err, &inputErr) || !strings.Contains(inputErr.Message, text) {
		t.Fatalf("err=%v, want an input error with %q", err, text)
	}
}

func TestTargetLifecycle(t *testing.T) {
	db := newTestDB(t)
	acme, other := newFixture(t, db, "Acme"), newFixture(t, db, "Other")
	service := NewService(db, testCipher(t), "https://auth.example.com")

	created, err := service.CreateTarget(acme.org, acme.input("Helpdesk"), "owner")
	if err != nil {
		t.Fatal(err)
	}
	target, err := service.GetTarget(acme.org, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if target.BaseURL != "https://scim.example.com/v2" || target.Enabled || target.DeleteOnRemoval ||
		target.Scope != models.SCIMTargetScopeApplication || *target.ApplicationID != acme.app || len(target.Teams) != 1 {
		t.Fatalf("target=%+v", target)
	}
	if bytes.Contains(target.CredentialEnc, []byte("first-token")) {
		t.Fatal("credential is stored in plain text")
	}

	// Another organisation sees nothing, and its application and team are refused.
	if list, err := service.ListTargets(other.org); err != nil || len(list) != 0 {
		t.Fatalf("other organisation list=%v err=%v", list, err)
	}
	for name, err := range map[string]error{
		"get":    func() error { _, err := service.GetTarget(other.org, target.ID); return err }(),
		"update": func() error { _, err := service.UpdateTarget(other.org, target.ID, TargetInput{}); return err }(),
		"delete": service.DeleteTarget(other.org, target.ID),
		"test":   func() error { _, err := service.TestTarget(context.Background(), other.org, target.ID); return err }(),
	} {
		if !errors.Is(err, ErrTargetNotFound) {
			t.Errorf("%s from another organisation: %v", name, err)
		}
	}
	_, err = service.UpdateTarget(acme.org, target.ID, TargetInput{ApplicationID: ptr(other.app.String())})
	wantInputError(t, err, "application not found")
	_, err = service.UpdateTarget(acme.org, target.ID, TargetInput{TeamIDs: &[]string{acme.team.String(), other.team.String()}})
	wantInputError(t, err, "team not found")

	// Names are unique per organisation, ignoring case.
	if _, err = service.CreateTarget(acme.org, acme.input("HELPDESK"), ""); !errors.Is(err, ErrTargetNameTaken) {
		t.Fatalf("duplicate name: %v", err)
	}
	if _, err = service.CreateTarget(other.org, other.input("Helpdesk"), ""); err != nil {
		t.Fatalf("same name in another organisation: %v", err)
	}

	// A partial update keeps everything else, including teams and the credential.
	updated, err := service.UpdateTarget(acme.org, target.ID, TargetInput{Enabled: ptr(true), Credential: ptr("")})
	if err != nil || !updated.Enabled || len(updated.Teams) != 1 || !bytes.Equal(updated.CredentialEnc, target.CredentialEnc) {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}

	// The stored credential must not follow a new base URL.
	_, err = service.UpdateTarget(acme.org, target.ID, TargetInput{BaseURL: ptr("https://evil.example.net/v2")})
	wantInputError(t, err, "credential again")
	if stored, _ := service.GetTarget(acme.org, target.ID); stored.BaseURL != target.BaseURL {
		t.Fatalf("refused update changed the base URL to %s", stored.BaseURL)
	}
	updated, err = service.UpdateTarget(acme.org, target.ID, TargetInput{
		BaseURL: ptr("https://new.example.com/scim"), Credential: ptr("second-token"),
		Scope: ptr(models.SCIMTargetScopeOrganization), TeamIDs: &[]string{},
	})
	if err != nil || updated.ApplicationID != nil || len(updated.Teams) != 0 {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	if plain, err := service.Cipher.Decrypt(updated.CredentialEnc, updated.CredentialKeyVersion); err != nil || plain != "second-token" {
		t.Fatalf("credential=%q err=%v", plain, err)
	}

	if err := service.DeleteTarget(acme.org, target.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteTarget(acme.org, target.ID); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestTargetValidation(t *testing.T) {
	db := newTestDB(t)
	f := newFixture(t, db, "Acme")
	service := NewService(db, testCipher(t), "https://auth.example.com")
	for name, test := range map[string]struct {
		change func(*TargetInput)
		want   string
	}{
		"no name":             {func(i *TargetInput) { i.Name = nil }, "name is required"},
		"no base URL":         {func(i *TargetInput) { i.BaseURL = nil }, "base URL is required"},
		"no credential":       {func(i *TargetInput) { i.Credential = nil }, "credential is required"},
		"http":                {func(i *TargetInput) { i.BaseURL = ptr("http://scim.example.com") }, "must use https"},
		"metadata address":    {func(i *TargetInput) { i.BaseURL = ptr("https://169.254.169.254/v2") }, "private"},
		"query":               {func(i *TargetInput) { i.BaseURL = ptr("https://scim.example.com/v2?a=b") }, "query"},
		"fragment":            {func(i *TargetInput) { i.BaseURL = ptr("https://scim.example.com/v2#a") }, "fragment"},
		"own address":         {func(i *TargetInput) { i.BaseURL = ptr("https://AUTH.example.com./scim/v2") }, "this Auth API"},
		"own address, 443":    {func(i *TargetInput) { i.BaseURL = ptr("https://auth.example.com:443/scim/v2") }, "this Auth API"},
		"Bearer prefix":       {func(i *TargetInput) { i.Credential = ptr("Bearer abc") }, "Bearer"},
		"header injection":    {func(i *TargetInput) { i.Credential = ptr("abc\r\nX-Evil: 1") }, "without spaces"},
		"unknown scope":       {func(i *TargetInput) { i.Scope = ptr("everyone") }, "scope must be"},
		"missing application": {func(i *TargetInput) { i.ApplicationID = nil }, "application is required"},
		"unused application":  {func(i *TargetInput) { i.Scope = ptr("organization") }, "not used"},
		"bad team":            {func(i *TargetInput) { i.TeamIDs = &[]string{"x"} }, "invalid team"},
	} {
		t.Run(name, func(t *testing.T) {
			input := f.input("Target")
			test.change(&input)
			_, err := service.CreateTarget(f.org, input, "")
			wantInputError(t, err, test.want)
		})
	}
	service.Cipher = nil
	if _, err := service.CreateTarget(f.org, f.input("No key"), ""); !errors.Is(err, ErrEncryptionDisabled) {
		t.Fatalf("without a key: %v", err)
	}
}

func TestTargetLimitHoldsInParallel(t *testing.T) {
	db := newTestDB(t)
	f := newFixture(t, db, "Acme")
	service := NewService(db, testCipher(t), "")
	var wg sync.WaitGroup
	results := make(chan error, MaxTargetsPerOrganization+5)
	for i := 0; i < cap(results); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.CreateTarget(f.org, f.input(fmt.Sprintf("Target %d", i)), "")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	refused := 0
	for err := range results {
		if errors.Is(err, ErrTargetLimit) {
			refused++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if refused != 5 {
		t.Fatalf("refused=%d, want 5", refused)
	}
}

func TestTargetCascadesAndMigration(t *testing.T) {
	db := newTestDB(t)
	f := newFixture(t, db, "Acme")
	service := NewService(db, testCipher(t), "")
	if _, err := service.CreateTarget(f.org, f.input("By app"), ""); err != nil {
		t.Fatal(err)
	}
	whole := f.input("Whole")
	whole.Scope, whole.ApplicationID = ptr(models.SCIMTargetScopeOrganization), nil
	if _, err := service.CreateTarget(f.org, whole, ""); err != nil {
		t.Fatal(err)
	}
	count := func(table string) (n int64) {
		t.Helper()
		if err := db.Table(table).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The startup AutoMigrate must accept the migrated tables, and a second run is harmless.
	if err := db.AutoMigrate(&models.SCIMTarget{}, &models.SCIMTargetTeam{}); err != nil {
		t.Fatal(err)
	}
	runMigration(t, db, "20261244_add_scim_targets.sql")
	var constraints int64
	db.Raw(`SELECT COUNT(*) FROM information_schema.table_constraints
		WHERE table_name IN ('scim_targets','scim_target_teams') AND constraint_type='FOREIGN KEY'`).Scan(&constraints)
	if constraints != 4 {
		t.Fatalf("foreign keys=%d, want 4 without duplicates", constraints)
	}
	if err := db.Exec(`UPDATE scim_targets SET application_id = NULL WHERE scope = 'application'`).Error; err == nil {
		t.Fatal("an application target without an application must be refused by the database")
	}

	db.Delete(&models.Team{}, "id = ?", f.team)
	if count("scim_target_teams") != 0 || count("scim_targets") != 2 {
		t.Fatal("deleting a team must only remove it from the selection")
	}
	db.Delete(&models.Application{}, "id = ?", f.app)
	if count("scim_targets") != 1 {
		t.Fatal("deleting an application must remove only its targets")
	}

	runMigration(t, db, "20261244_add_scim_targets_rollback.sql")
	if db.Migrator().HasTable("scim_targets") || db.Migrator().HasTable("scim_target_teams") || count("organizations") != 1 {
		t.Fatal("rollback must remove only the new tables")
	}
	// A new installation creates the tables at startup, before the SQL migration runs.
	if err := db.AutoMigrate(&models.SCIMTarget{}, &models.SCIMTargetTeam{}); err != nil {
		t.Fatal(err)
	}
	runMigration(t, db, "20261244_add_scim_targets.sql")
}

func TestReencryptCredentials(t *testing.T) {
	db := newTestDB(t)
	f := newFixture(t, db, "Acme")
	created, err := NewService(db, testCipher(t), "").CreateTarget(f.org, f.input("Target"), "")
	if err != nil {
		t.Fatal(err)
	}
	rotating, err := webhook.NewRotatingCipher(testKey(2), 2, testKey(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		dryRun            bool
		migrated, current int
		version           int16
	}{{true, 1, 0, 1}, {false, 1, 0, 2}, {false, 0, 1, 2}} {
		result, err := ReencryptCredentials(db, rotating, step.dryRun)
		if err != nil || result.Migrated != step.migrated || result.AlreadyCurrent != step.current {
			t.Fatalf("step=%+v result=%+v err=%v", step, result, err)
		}
		var stored models.SCIMTarget
		if err := db.First(&stored, "id = ?", created.ID).Error; err != nil || stored.CredentialKeyVersion != step.version {
			t.Fatalf("version=%d err=%v", stored.CredentialKeyVersion, err)
		}
		if plain, err := rotating.Decrypt(stored.CredentialEnc, stored.CredentialKeyVersion); err != nil || plain != "first-token" {
			t.Fatalf("credential=%q err=%v", plain, err)
		}
	}
	if _, err := ReencryptCredentials(db, nil, true); !errors.Is(err, webhook.ErrEncryptionKeyMissing) {
		t.Fatalf("without a key: %v", err)
	}
}

func TestConnection(t *testing.T) {
	db := newTestDB(t)
	f := newFixture(t, db, "Acme")
	service := NewService(db, testCipher(t), "")

	const config = `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"]}`
	const list = `{"schemas":["urn:ietf:params:scim:api:messages:2.0:ListResponse"],"totalResults":0}`
	reply := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	var configHandler, usersHandler http.HandlerFunc
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/ServiceProviderConfig", func(w http.ResponseWriter, r *http.Request) { configHandler(w, r) })
	mux.HandleFunc("GET /v2/Users", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer first-token" || !strings.HasPrefix(r.URL.Query().Get("filter"), `userName eq "`) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		usersHandler(w, r)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	t.Setenv(AllowPrivateHostsEnv, strings.TrimPrefix(server.URL, "http://"))
	input := f.input("Local")
	input.BaseURL = ptr(server.URL + "/v2")
	target, err := service.CreateTarget(f.org, input, "")
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, config, users http.HandlerFunc, want Outcome) {
		t.Helper()
		configHandler, usersHandler = config, users
		got, err := service.TestTarget(context.Background(), f.org, target.ID)
		if err != nil || got != want || got.Message() == "" {
			t.Errorf("%s: outcome=%q message=%q err=%v, want %q", name, got, got.Message(), err, want)
		}
	}
	ok := reply(200, config)
	check("connected", ok, reply(200, list), OutcomeOK)
	check("credential rejected after a public config", ok, reply(401, ""), OutcomeCredentialRejected)
	check("wrong path", reply(404, ""), nil, OutcomeNotFound)
	check("rate limited", ok, reply(429, ""), OutcomeRateLimited)
	check("server error", ok, reply(503, ""), OutcomeServerError)
	check("web page", reply(200, "<html>"), nil, OutcomeUnexpectedResponse)
	check("oversized", reply(200, `{"a":"`+strings.Repeat("a", maxResponseBytes)+`"}`), nil, OutcomeUnexpectedResponse)
	check("redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/v2/Users", http.StatusFound)
	}, reply(200, config), OutcomeConnectionFailed)

	// Removing the host from the allowlist takes effect without saving the target again.
	t.Setenv(AllowPrivateHostsEnv, "")
	check("no longer allowed", ok, reply(200, list), OutcomeAddressNotAllowed)
	t.Setenv(AllowPrivateHostsEnv, strings.TrimPrefix(server.URL, "http://"))

	service.Cipher, _ = webhook.NewCipher(testKey(9))
	check("wrong encryption key", ok, reply(200, list), OutcomeCredentialMissing)
	service.Cipher = testCipher(t)
	server.Close()
	check("server down", ok, reply(200, list), OutcomeConnectionFailed)
}
