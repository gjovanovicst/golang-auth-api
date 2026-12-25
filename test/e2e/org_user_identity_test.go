//go:build e2e

package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

// TestOrgUserIdentity verifies the org-level identity switch: one user identity per
// (organisation, email), access confirmation for an existing identity in a new app,
// membership enforcement, and the org_id token claim.
func TestOrgUserIdentity(t *testing.T) {
	db := openDatabase(t)
	seedFixtures(t, db)
	c := newClient()
	waitForReady(t, c)

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	status, appBody := adminCallWithOrg(t, http.MethodPost, "/admin/apps", map[string]any{
		"tenant_id": defaultTenant,
		"name":      "E2E Org Identity App " + suffix,
	}, defaultOrganizationID)
	if status != http.StatusCreated {
		t.Fatalf("create second app: status %d, body %v", status, appBody)
	}
	secondAppID, _ := appBody["id"].(string)
	if secondAppID == "" {
		t.Fatalf("second app id missing: %v", appBody)
	}

	email := fmt.Sprintf("orgident-%s@example.com", suffix)
	password := testPassword
	t.Cleanup(func() {
		_ = db.Exec("DELETE FROM user_app_memberships WHERE user_id IN (SELECT id FROM users WHERE email = ?)", email).Error
		_ = db.Exec("DELETE FROM users WHERE email = ?", email).Error
	})

	// Register in the default app and verify the email.
	res := c.call(t, http.MethodPost, "/register", map[string]any{"email": email, "password": password}, "")
	c.expect(t, res, http.StatusCreated, "register in default app")
	userID := lookupUserID(t, db, email)
	verify := c.call(t, http.MethodGet, "/verify-email?token="+verificationToken(t, userID), nil, "")
	c.expect(t, verify, http.StatusOK, "verify email")

	// Register the same email in a second app of the same organisation: no second
	// identity, and no membership yet.
	secondClient := newClient()
	secondClient.appID = secondAppID
	res = secondClient.call(t, http.MethodPost, "/register", map[string]any{"email": email, "password": "DifferentPass!123"}, "")
	c.expect(t, res, http.StatusCreated, "register existing identity in second app")

	var userCount int64
	if err := db.Raw("SELECT COUNT(*) FROM users WHERE organization_id = ? AND lower(email) = lower(?)", defaultOrganizationID, email).Scan(&userCount).Error; err != nil {
		t.Fatalf("count identities: %v", err)
	}
	if userCount != 1 {
		t.Fatalf("expected one org identity, got %d", userCount)
	}
	var secondMembership int64
	if err := db.Raw("SELECT COUNT(*) FROM user_app_memberships WHERE user_id = ? AND app_id = ?", userID, secondAppID).Scan(&secondMembership).Error; err != nil {
		t.Fatalf("count second membership: %v", err)
	}
	if secondMembership != 0 {
		t.Fatalf("registration must not create second-app membership before confirmation, got %d", secondMembership)
	}
	res = secondClient.call(t, http.MethodPost, "/login", map[string]any{"email": email, "password": password}, "")
	c.expect(t, res, http.StatusUnauthorized, "login without membership")

	// Find the confirmation token the API stored in Redis (a real user reads it from email).
	token := appAccessToken(t, secondAppID, userID)
	confirmURL := "/confirm-app-access?token=" + token + "&email=" + email
	res = secondClient.call(t, http.MethodGet, confirmURL, nil, "")
	c.expect(t, res, http.StatusOK, "confirm app access")
	res = secondClient.call(t, http.MethodGet, confirmURL, nil, "")
	c.expect(t, res, http.StatusUnauthorized, "reuse access confirmation token")

	if err := db.Raw("SELECT COUNT(*) FROM user_app_memberships WHERE user_id = ? AND app_id = ?", userID, secondAppID).Scan(&secondMembership).Error; err != nil {
		t.Fatalf("count confirmed second membership: %v", err)
	}
	if secondMembership != 1 {
		t.Fatalf("expected second-app membership after confirmation, got %d", secondMembership)
	}

	// Login now succeeds with the original org password and the token carries org_id.
	res = secondClient.call(t, http.MethodPost, "/login", map[string]any{"email": email, "password": password}, "")
	c.expect(t, res, http.StatusOK, "login after membership confirmation")
	accessToken, _ := res.body["access_token"].(string)
	if accessToken == "" {
		t.Fatalf("login response has no access token: %v", res.body)
	}
	orgClaim := tokenOrgID(t, accessToken)
	if orgClaim != defaultOrganizationID {
		t.Fatalf("access token org_id = %q, want %s", orgClaim, defaultOrganizationID)
	}
	refreshToken, _ := res.body["refresh_token"].(string)

	// Removing the app membership revokes access to that app immediately (access token,
	// session refresh) while the identity keeps its other app membership.
	status, removeBody := adminCallWithOrg(t, http.MethodDelete, "/admin/users/"+userID+"/memberships/"+secondAppID, nil, defaultOrganizationID)
	if status != http.StatusNoContent {
		t.Fatalf("revoke second app membership: status %d, body %v", status, removeBody)
	}
	res = secondClient.call(t, http.MethodGet, "/profile", nil, accessToken)
	c.expect(t, res, http.StatusUnauthorized, "profile after membership removal")
	res = secondClient.call(t, http.MethodPost, "/refresh-token", map[string]any{"refresh_token": refreshToken}, "")
	c.expect(t, res, http.StatusUnauthorized, "refresh after membership removal")
	res = c.call(t, http.MethodGet, "/profile", nil, accessToken)
	// The token was issued for the second app, so it is not valid for the default app.
	c.expect(t, res, http.StatusUnauthorized, "second-app token on default app")
}

// appAccessToken scans Redis for the access confirmation token bound to app+user.
func appAccessToken(t *testing.T, appID, userID string) string {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{
		Addr:     env("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       0,
	})
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	keys, err := rdb.Keys(ctx, "app_access:*").Result()
	if err != nil {
		t.Fatalf("scan access confirmation tokens: %v", err)
	}
	want := appID + ":" + userID
	for _, key := range keys {
		value, getErr := rdb.Get(ctx, key).Result()
		if getErr == nil && value == want {
			return strings.TrimPrefix(key, "app_access:")
		}
	}
	t.Fatalf("access confirmation token for app %s user %s not found", appID, userID)
	return ""
}

// tokenOrgID decodes the JWT payload without verifying it (the E2E process does not need
// the API's signing secret) and returns the org_id claim.
func tokenOrgID(t *testing.T, token string) string {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		t.Fatalf("malformed JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode JWT payload: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("parse JWT claims: %v", err)
	}
	orgID, _ := claims["org_id"].(string)
	return orgID
}
