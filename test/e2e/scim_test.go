//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// TestSCIMProvisioning covers SCIM 2.0 token lifecycle, Users/Groups mapping, PATCH,
// deprovisioning with session revocation, discovery endpoints and organisation isolation.
func TestSCIMProvisioning(t *testing.T) {
	db := openDatabase(t)
	seedFixtures(t, db)
	c := newClient()
	waitForReady(t, c)

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]

	// Token creation through the super-admin API. Only the creation response shows it.
	status, tokenBody := adminCallWithOrg(t, http.MethodPost, "/admin/scim-tokens", map[string]any{
		"label": "E2E SCIM " + suffix,
	}, defaultOrganizationID)
	if status != http.StatusCreated {
		t.Fatalf("create SCIM token: status %d, body %v", status, tokenBody)
	}
	scimToken, _ := tokenBody["token"].(string)
	tokenID, _ := tokenBody["id"].(string)
	if scimToken == "" || tokenID == "" {
		t.Fatalf("SCIM token response missing token/id: %v", tokenBody)
	}
	var storedHash string
	if err := db.Raw("SELECT token_hash FROM scim_tokens WHERE id = ?", tokenID).Scan(&storedHash).Error; err != nil || storedHash == "" || storedHash == scimToken {
		t.Fatalf("SCIM token must be stored as a hash, got %q err %v", storedHash, err)
	}
	t.Cleanup(func() {
		_, _ = adminCallWithOrg(t, http.MethodDelete, "/admin/scim-tokens/"+tokenID, nil, defaultOrganizationID)
	})

	scimClient := newClient()
	scimClient.appID = defaultAppID
	if res := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, ""); res.status != http.StatusUnauthorized {
		t.Fatalf("SCIM without token: expected 401, got %d", res.status)
	}
	if res := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, "scim_invalid"); res.status != http.StatusUnauthorized {
		t.Fatalf("SCIM with invalid token: expected 401, got %d", res.status)
	}

	// Discovery endpoints.
	for _, path := range []string{"/scim/v2/ServiceProviderConfig", "/scim/v2/ResourceTypes", "/scim/v2/Schemas"} {
		res := scimClient.call(t, http.MethodGet, path, nil, scimToken)
		scimClient.expect(t, res, http.StatusOK, path)
	}

	// SCIM-created identity: organisation user only, no app membership invented.
	scimEmail := "scimuser" + suffix + "@example.com"
	createRes := scimClient.call(t, http.MethodPost, "/scim/v2/Users", map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"userName":   scimEmail,
		"externalId": "ext-" + suffix,
		"name":       map[string]any{"givenName": "SCIM", "familyName": "User"},
		"active":     true,
	}, scimToken)
	scimClient.expect(t, createRes, http.StatusCreated, "create SCIM user")
	scimUserID, _ := createRes.body["id"].(string)
	if scimUserID == "" || createRes.body["userName"] != scimEmail || createRes.body["active"] != true {
		t.Fatalf("unexpected SCIM user response: %v", createRes.body)
	}
	if count := scimMembershipCount(t, db, scimUserID, defaultAppID); count != 0 {
		t.Fatalf("SCIM create must not invent app membership, got %d", count)
	}

	// Duplicate userName → 409 uniqueness.
	dup := scimClient.call(t, http.MethodPost, "/scim/v2/Users", map[string]any{"userName": scimEmail}, scimToken)
	scimClient.expect(t, dup, http.StatusConflict, "duplicate SCIM user")

	// Filter + PATCH name.
	filterRes := scimClient.call(t, http.MethodGet, "/scim/v2/Users?filter="+url.QueryEscape(`userName eq "`+scimEmail+`"`), nil, scimToken)
	scimClient.expect(t, filterRes, http.StatusOK, "filter SCIM users")
	if total, _ := filterRes.body["totalResults"].(float64); total != 1 {
		t.Fatalf("SCIM filter expected 1 result, got %v", filterRes.body)
	}
	patchRes := scimClient.call(t, http.MethodPatch, "/scim/v2/Users/"+scimUserID, map[string]any{
		"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		"Operations": []map[string]any{
			{"op": "replace", "path": "name.givenName", "value": "Changed"},
			{"op": "replace", "path": "active", "value": true},
		},
	}, scimToken)
	scimClient.expect(t, patchRes, http.StatusOK, "patch SCIM user")

	// Give the SCIM-created identity application access and a password, then establish a
	// session: SCIM deprovisioning must revoke it.
	status, membershipBody := adminCallWithOrg(t, http.MethodPost, "/admin/users/"+scimUserID+"/memberships", map[string]any{"app_id": defaultAppID}, defaultOrganizationID)
	if status != http.StatusCreated {
		t.Fatalf("grant SCIM user app access: status %d, body %v", status, membershipBody)
	}
	if count := scimMembershipCount(t, db, scimUserID, defaultAppID); count != 1 {
		t.Fatalf("SCIM user should have one app membership after admin grant, got %d", count)
	}
	passwordHash, hashErr := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if hashErr != nil {
		t.Fatalf("hash test password: %v", hashErr)
	}
	if err := db.Exec("UPDATE users SET password_hash = ?, email_verified = true WHERE id = ?", string(passwordHash), scimUserID).Error; err != nil {
		t.Fatalf("set SCIM user password: %v", err)
	}
	login := c.call(t, http.MethodPost, "/login", map[string]any{"email": scimEmail, "password": testPassword}, "")
	c.expect(t, login, http.StatusOK, "login SCIM-managed user")
	access, _ := login.body["access_token"].(string)
	refresh, _ := login.body["refresh_token"].(string)

	deactivate := scimClient.call(t, http.MethodPatch, "/scim/v2/Users/"+scimUserID, map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		"Operations": []map[string]any{{"op": "replace", "path": "active", "value": false}},
	}, scimToken)
	scimClient.expect(t, deactivate, http.StatusOK, "SCIM deactivate user")
	if deactivate.body["active"] != false {
		t.Fatalf("SCIM deactivate response not inactive: %v", deactivate.body)
	}
	profile := c.call(t, http.MethodGet, "/profile", nil, access)
	c.expect(t, profile, http.StatusUnauthorized, "profile after SCIM deactivation")
	refreshed := c.call(t, http.MethodPost, "/refresh-token", map[string]any{"refresh_token": refresh}, "")
	if refreshed.status != http.StatusUnauthorized && refreshed.status != http.StatusBadRequest {
		t.Fatalf("refresh after SCIM deactivation: expected 401, got %d", refreshed.status)
	}
	reactivate := scimClient.call(t, http.MethodPatch, "/scim/v2/Users/"+scimUserID, map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		"Operations": []map[string]any{{"op": "replace", "path": "active", "value": true}},
	}, scimToken)
	scimClient.expect(t, reactivate, http.StatusOK, "SCIM reactivate user")
	if relogin := c.call(t, http.MethodPost, "/login", map[string]any{"email": scimEmail, "password": testPassword}, ""); relogin.status != http.StatusOK {
		t.Fatalf("login after SCIM reactivation: expected 200, got %d", relogin.status)
	}

	// Groups → teams; membership changes update team_members.
	groupMemberEmail := "scimgroup" + suffix + "@example.com"
	secondUserRes := scimClient.call(t, http.MethodPost, "/scim/v2/Users", map[string]any{
		"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:User"}, "userName": groupMemberEmail, "active": true,
	}, scimToken)
	scimClient.expect(t, secondUserRes, http.StatusCreated, "create second SCIM user")
	var groupMemberID string
	if err := db.Raw("SELECT id::text FROM users WHERE email = ?", groupMemberEmail).Scan(&groupMemberID).Error; err != nil || groupMemberID == "" {
		t.Fatalf("look up second SCIM user: %v", err)
	}
	groupName := "SCIM Group " + suffix
	groupRes := scimClient.call(t, http.MethodPost, "/scim/v2/Groups", map[string]any{
		"schemas":     []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
		"displayName": groupName,
		"externalId":  "grp-" + suffix,
		"members":     []map[string]any{{"value": scimUserID}},
	}, scimToken)
	scimClient.expect(t, groupRes, http.StatusCreated, "create SCIM group")
	groupID, _ := groupRes.body["id"].(string)
	if groupID == "" || groupRes.body["displayName"] != groupName {
		t.Fatalf("unexpected SCIM group response: %v", groupRes.body)
	}
	if count := scimTeamMemberCount(t, db, groupID); count != 1 {
		t.Fatalf("SCIM group should have one team member, got %d", count)
	}
	addMember := scimClient.call(t, http.MethodPatch, "/scim/v2/Groups/"+groupID, map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		"Operations": []map[string]any{{"op": "add", "path": "members", "value": []map[string]any{{"value": groupMemberID}}}},
	}, scimToken)
	scimClient.expect(t, addMember, http.StatusOK, "SCIM add group member")
	if count := scimTeamMemberCount(t, db, groupID); count != 2 {
		t.Fatalf("SCIM group should have two team members, got %d", count)
	}
	removeMember := scimClient.call(t, http.MethodPatch, "/scim/v2/Groups/"+groupID, map[string]any{
		"schemas":    []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"},
		"Operations": []map[string]any{{"op": "remove", "path": fmt.Sprintf(`members[value eq "%s"]`, groupMemberID)}},
	}, scimToken)
	scimClient.expect(t, removeMember, http.StatusOK, "SCIM remove group member")
	if count := scimTeamMemberCount(t, db, groupID); count != 1 {
		t.Fatalf("SCIM group should have one team member after remove, got %d", count)
	}
	groupFilter := scimClient.call(t, http.MethodGet, "/scim/v2/Groups?filter="+url.QueryEscape(`displayName eq "`+groupName+`"`), nil, scimToken)
	scimClient.expect(t, groupFilter, http.StatusOK, "filter SCIM groups")
	if total, _ := groupFilter.body["totalResults"].(float64); total != 1 {
		t.Fatalf("SCIM group filter expected 1 result, got %v", groupFilter.body)
	}
	groupDelete := scimClient.call(t, http.MethodDelete, "/scim/v2/Groups/"+groupID, nil, scimToken)
	scimClient.expect(t, groupDelete, http.StatusNoContent, "delete SCIM group")
	if count := scimTeamMemberCount(t, db, groupID); count != 0 {
		t.Fatalf("SCIM group delete should remove team members, got %d", count)
	}

	// Cross-organisation isolation: a token for another organisation cannot see this org's
	// users. The organisation has no tenants, so cleanup is a simple delete.
	orgName := "SCIM Other Org " + suffix
	status, orgBody := adminCall(t, http.MethodPost, "/admin/organizations", map[string]any{"name": orgName})
	if status != http.StatusCreated {
		t.Fatalf("create second organization: status %d, body %v", status, orgBody)
	}
	otherOrgID, _ := orgBody["id"].(string)
	t.Cleanup(func() { _, _ = adminCall(t, http.MethodDelete, "/admin/organizations/"+otherOrgID, nil) })
	status, otherTokenBody := adminCallWithOrg(t, http.MethodPost, "/admin/scim-tokens", map[string]any{"label": "Other org SCIM " + suffix}, otherOrgID)
	if status != http.StatusCreated {
		t.Fatalf("create other-org SCIM token: status %d, body %v", status, otherTokenBody)
	}
	otherToken, _ := otherTokenBody["token"].(string)
	cross := scimClient.call(t, http.MethodGet, "/scim/v2/Users/"+scimUserID, nil, otherToken)
	scimClient.expect(t, cross, http.StatusNotFound, "cross-org SCIM user")
	otherList := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, otherToken)
	scimClient.expect(t, otherList, http.StatusOK, "other-org SCIM user list")
	if total, _ := otherList.body["totalResults"].(float64); total != 0 {
		t.Fatalf("other organisation SCIM list should be empty, got %v", otherList.body)
	}

	// Rotation invalidates the old secret; revocation invalidates the new one.
	status, rotated := adminCallWithOrg(t, http.MethodPost, "/admin/scim-tokens/"+tokenID+"/rotate", nil, defaultOrganizationID)
	if status != http.StatusOK {
		t.Fatalf("rotate SCIM token: status %d, body %v", status, rotated)
	}
	rotatedToken, _ := rotated["token"].(string)
	if rotatedToken == "" || rotatedToken == scimToken {
		t.Fatalf("rotation did not return a new token")
	}
	oldTokenRes := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, scimToken)
	scimClient.expect(t, oldTokenRes, http.StatusUnauthorized, "old SCIM token after rotation")
	newTokenRes := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, rotatedToken)
	scimClient.expect(t, newTokenRes, http.StatusOK, "rotated SCIM token")
	if status, _ := adminCallWithOrg(t, http.MethodDelete, "/admin/scim-tokens/"+tokenID, nil, defaultOrganizationID); status != http.StatusNoContent {
		t.Fatalf("revoke SCIM token: expected 204, got %d", status)
	}
	revokedTokenRes := scimClient.call(t, http.MethodGet, "/scim/v2/Users", nil, rotatedToken)
	scimClient.expect(t, revokedTokenRes, http.StatusUnauthorized, "revoked SCIM token")
}

func scimMembershipCount(t *testing.T, db *gorm.DB, userID, appID string) int64 {
	t.Helper()
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM user_app_memberships WHERE user_id = ? AND app_id = ?", userID, appID).Scan(&count).Error; err != nil {
		t.Fatalf("count SCIM membership: %v", err)
	}
	return count
}

func scimTeamMemberCount(t *testing.T, db *gorm.DB, teamID string) int64 {
	t.Helper()
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM team_members WHERE team_id = ?", teamID).Scan(&count).Error; err != nil {
		t.Fatalf("count SCIM team members: %v", err)
	}
	return count
}
