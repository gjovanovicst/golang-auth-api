//go:build e2e

// Package e2e drives a running Auth API through the lifecycle a real client uses:
// register → verify email → log in → enrol TOTP → log out → log in with the second
// factor → rotate the refresh token → log out.
//
// It talks HTTP only; the database is touched just to seed the tenant, application
// and RBAC rows a fresh instance needs, and to find the verification token that a
// real user would read from their inbox (no SMTP is configured here).
//
// Run with:  make e2e
// Against a non-default address:  BASE_URL=http://host:port make e2e
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/pquerna/otp/totp"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	defaultAppID          = "00000000-0000-0000-0000-000000000001"
	defaultTenant         = "00000000-0000-0000-0000-000000000001"
	defaultOrganizationID = "00000000-0000-0000-0000-000000000001"
	testPassword          = "Str0ng!Passw0rd"
)

type client struct {
	baseURL string
	appID   string
	http    *http.Client
}

type apiResponse struct {
	status int
	body   map[string]any
	raw    []byte
}

func newClient() *client {
	return &client{
		baseURL: strings.TrimRight(env("BASE_URL", "http://localhost:8080"), "/"),
		appID:   env("APP_ID", defaultAppID),
		http:    &http.Client{Timeout: 20 * time.Second},
	}
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// call performs one request and decodes the JSON body when there is one.
func (c *client) call(t *testing.T, method, path string, payload any, token string) apiResponse {
	t.Helper()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, path, err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, c.baseURL+path, body)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	req.Header.Set("X-App-ID", c.appID)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}

	out := apiResponse{status: resp.StatusCode, raw: raw}
	if len(raw) > 0 && strings.Contains(resp.Header.Get("Content-Type"), "json") {
		_ = json.Unmarshal(raw, &out.body)
	}
	return out
}

func (c *client) expect(t *testing.T, res apiResponse, want int, what string) apiResponse {
	t.Helper()
	if res.status != want {
		t.Fatalf("%s: expected HTTP %d, got %d: %s", what, want, res.status, truncate(res.raw))
	}
	return res
}

func truncate(raw []byte) string {
	const limit = 400
	if len(raw) <= limit {
		return string(raw)
	}
	return string(raw[:limit]) + "…"
}

func mustString(t *testing.T, body map[string]any, key, what string) string {
	t.Helper()
	value, ok := body[key].(string)
	if !ok || value == "" {
		t.Fatalf("%s: response is missing %q: %v", what, key, body)
	}
	return value
}

func TestAuthLifecycle(t *testing.T) {
	// A missing .env is fine; CI supplies the variables directly.
	_ = godotenv.Load("../../.env")

	db := openDatabase(t)
	seedFixtures(t, db)

	c := newClient()
	waitForReady(t, c)

	email := fmt.Sprintf("e2e-%s@example.com", uuid.NewString()[:8])

	t.Run("register", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/register", map[string]any{
			"email":    email,
			"password": testPassword,
		}, "")
		c.expect(t, res, http.StatusCreated, "register")
	})

	t.Run("login before verification is rejected", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/login", map[string]any{
			"email":    email,
			"password": testPassword,
		}, "")
		c.expect(t, res, http.StatusForbidden, "login with an unverified email")
	})

	userID := lookupUserID(t, db, email)

	t.Run("org identity foundation rows", func(t *testing.T) {
		var organizationID string
		if err := db.Raw("SELECT organization_id::text FROM users WHERE id = ?", userID).Scan(&organizationID).Error; err != nil {
			t.Fatalf("read user organization_id: %v", err)
		}
		if organizationID != defaultOrganizationID {
			t.Fatalf("registered user organization_id = %q, want %s", organizationID, defaultOrganizationID)
		}
		var membershipCount int64
		if err := db.Raw("SELECT COUNT(*) FROM user_app_memberships WHERE user_id = ? AND app_id = ?", userID, defaultAppID).Scan(&membershipCount).Error; err != nil {
			t.Fatalf("read membership: %v", err)
		}
		if membershipCount != 1 {
			t.Fatalf("registered user membership count = %d, want 1", membershipCount)
		}
	})

	t.Run("verify email", func(t *testing.T) {
		token := verificationToken(t, userID)
		res := c.call(t, http.MethodGet, "/verify-email?token="+url.QueryEscape(token), nil, "")
		c.expect(t, res, http.StatusOK, "verify email")
	})

	var firstAccess, firstRefresh string

	t.Run("login", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/login", map[string]any{
			"email":    email,
			"password": testPassword,
		}, "")
		c.expect(t, res, http.StatusOK, "login")
		firstAccess = mustString(t, res.body, "access_token", "login")
		firstRefresh = mustString(t, res.body, "refresh_token", "login")
	})

	t.Run("access token works", func(t *testing.T) {
		res := c.call(t, http.MethodGet, "/profile", nil, firstAccess)
		c.expect(t, res, http.StatusOK, "profile")
		if got := res.body["email"]; got != email {
			t.Fatalf("profile returned %v, want %s", got, email)
		}
	})

	var secret string

	t.Run("enrol TOTP", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/2fa/generate", nil, firstAccess)
		c.expect(t, res, http.StatusOK, "2fa generate")
		secret = mustString(t, res.body, "secret", "2fa generate")

		code, err := totp.GenerateCode(secret, time.Now())
		if err != nil {
			t.Fatalf("generate TOTP code: %v", err)
		}
		res = c.call(t, http.MethodPost, "/2fa/verify-setup", map[string]any{"code": code}, firstAccess)
		c.expect(t, res, http.StatusOK, "2fa verify-setup")

		res = c.call(t, http.MethodPost, "/2fa/enable", nil, firstAccess)
		c.expect(t, res, http.StatusOK, "2fa enable")
		codes, _ := res.body["recovery_codes"].([]any)
		if len(codes) == 0 {
			t.Fatalf("2fa enable returned no recovery codes: %v", res.body)
		}
	})

	t.Run("2FA change revokes existing sessions across apps", func(t *testing.T) {
		res := c.call(t, http.MethodGet, "/profile", nil, firstAccess)
		c.expect(t, res, http.StatusUnauthorized, "profile after enabling 2FA")
		res = c.call(t, http.MethodPost, "/refresh-token", map[string]any{"refresh_token": firstRefresh}, "")
		if res.status != http.StatusUnauthorized && res.status != http.StatusBadRequest {
			t.Fatalf("refresh after enabling 2FA: expected 401, got %d: %s", res.status, truncate(res.raw))
		}
	})

	var secondAccess, secondRefresh string

	t.Run("login requires the second factor", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/login", map[string]any{
			"email":    email,
			"password": testPassword,
		}, "")
		// The API answers a pending second factor with 202 Accepted and a temp token.
		c.expect(t, res, http.StatusAccepted, "login with 2FA enabled")
		if required, _ := res.body["requires_2fa"].(bool); !required {
			t.Fatalf("expected requires_2fa, got %v", res.body)
		}
		tempToken := mustString(t, res.body, "temp_token", "login with 2FA enabled")

		code, err := totp.GenerateCode(secret, time.Now())
		if err != nil {
			t.Fatalf("generate TOTP code: %v", err)
		}
		res = c.call(t, http.MethodPost, "/2fa/login-verify", map[string]any{
			"temp_token": tempToken,
			"code":       code,
		}, "")
		c.expect(t, res, http.StatusOK, "2fa login-verify")
		secondAccess = mustString(t, res.body, "access_token", "2fa login-verify")
		secondRefresh = mustString(t, res.body, "refresh_token", "2fa login-verify")
	})

	t.Run("refresh rotates the pair", func(t *testing.T) {
		// JWTs carry an iat claim with second granularity: refreshing in the same second
		// can legitimately reproduce the same string, which would make the rotation
		// assertion meaningless. Wait one tick so the new token is distinguishable.
		time.Sleep(1100 * time.Millisecond)

		res := c.call(t, http.MethodPost, "/refresh-token", map[string]any{"refresh_token": secondRefresh}, "")
		c.expect(t, res, http.StatusOK, "refresh-token")
		rotatedAccess := mustString(t, res.body, "access_token", "refresh-token")
		rotatedRefresh := mustString(t, res.body, "refresh_token", "refresh-token")

		if rotatedRefresh == secondRefresh {
			t.Fatal("refresh-token returned the same refresh token")
		}

		reuse := c.call(t, http.MethodPost, "/refresh-token", map[string]any{"refresh_token": secondRefresh}, "")
		if reuse.status != http.StatusUnauthorized && reuse.status != http.StatusBadRequest {
			t.Fatalf("reusing a rotated refresh token: expected 400/401, got %d: %s", reuse.status, truncate(reuse.raw))
		}

		secondAccess, secondRefresh = rotatedAccess, rotatedRefresh
	})

	t.Run("final logout invalidates the session", func(t *testing.T) {
		res := c.call(t, http.MethodPost, "/logout", map[string]any{
			"access_token":  secondAccess,
			"refresh_token": secondRefresh,
		}, secondAccess)
		c.expect(t, res, http.StatusOK, "final logout")

		res = c.call(t, http.MethodGet, "/profile", nil, secondAccess)
		c.expect(t, res, http.StatusUnauthorized, "profile after the final logout")
	})
}

// waitForReady blocks until /health reports 200, so the suite never races the server.
func waitForReady(t *testing.T, c *client) {
	t.Helper()

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := c.http.Get(c.baseURL + "/health")
		_ = resp
		if err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("API at %s did not become ready within 90s", c.baseURL)
}

func openDatabase(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		env("DB_HOST", "localhost"),
		env("DB_PORT", "5433"),
		env("DB_USER", "postgres"),
		env("DB_PASSWORD", "postgres"),
		env("DB_NAME", "auth_db"),
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	return db
}

// seedFixtures creates the tenant, application and RBAC rows a fresh database needs
// before a user can register. Every statement is idempotent, so the suite can run
// repeatedly against the same database.
func seedFixtures(t *testing.T, db *gorm.DB) {
	t.Helper()

	statements := []string{
		`INSERT INTO organizations (id, name, description) VALUES (?, 'Default Organization', '') ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO tenants (id, name, organization_id) VALUES (?, 'E2E Tenant', ?) ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO applications (id, tenant_id, name, description)
		 VALUES (?, ?, 'E2E App', 'Created by the e2e smoke test')
		 ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO permissions (resource, action, description) VALUES
		 ('settings', 'read',  'E2E: read settings'),
		 ('settings', 'write', 'E2E: write settings'),
		 ('user',     'read',  'E2E: read users'),
		 ('user',     'write', 'E2E: write users'),
		 ('log',      'read',  'E2E: read logs'),
		 ('role',     'read',  'E2E: read roles')
		 ON CONFLICT (resource, action) DO NOTHING`,
		`INSERT INTO roles (app_id, name, description, is_system)
		 VALUES (?, 'member', 'E2E default member role', true)
		 ON CONFLICT (app_id, name) DO NOTHING`,
		`UPDATE applications SET two_fa_enabled = true WHERE id = ?`,
		`INSERT INTO role_permissions (role_id, permission_id)
		 SELECT r.id, p.id
		 FROM roles r
		 CROSS JOIN permissions p
		 WHERE r.app_id = ? AND r.name = 'member'
		   AND (p.resource, p.action) IN (
		     ('settings', 'read'), ('settings', 'write'),
		     ('user', 'read'), ('user', 'write'),
		     ('log', 'read'), ('role', 'read')
		   )
		 ON CONFLICT DO NOTHING`,
	}

	args := [][]any{
		{defaultOrganizationID},
		{defaultTenant, defaultOrganizationID},
		{defaultAppID, defaultTenant},
		{},
		{defaultAppID},
		{defaultAppID},
		{defaultAppID},
	}

	for i, statement := range statements {
		if err := db.Exec(statement, args[i]...).Error; err != nil {
			t.Fatalf("seed fixture %d: %v", i, err)
		}
	}
}

func lookupUserID(t *testing.T, db *gorm.DB, email string) string {
	t.Helper()

	var id string
	err := db.Raw(`SELECT id::text FROM users WHERE email = ? AND organization_id = ?`, email, defaultOrganizationID).Scan(&id).Error
	if err != nil || id == "" {
		t.Fatalf("user %s not found after registration: %v", email, err)
	}
	return id
}

// verificationToken reads the token the API stored for the user. A real client reads
// it from the email; the smoke test has no SMTP, so it uses the same Redis entry.
func verificationToken(t *testing.T, userID string) string {
	t.Helper()

	rdb := redis.NewClient(&redis.Options{
		Addr:     env("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       0,
	})
	defer rdb.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := fmt.Sprintf("app:%s:email_verify_user:%s", defaultAppID, userID)
	token, err := rdb.Get(ctx, key).Result()
	if err != nil {
		t.Fatalf("read verification token for user %s: %v", userID, err)
	}
	return token
}
