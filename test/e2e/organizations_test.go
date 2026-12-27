//go:build e2e

package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	rbacpkg "github.com/gjovanovicst/auth_api/internal/rbac"
	"github.com/google/uuid"
)

// adminCall performs an admin API request with the static ADMIN_API_KEY.
func adminCall(t *testing.T, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	return adminCallWithOrg(t, method, path, payload, "")
}

// adminCallWithOrg performs an admin API request and optionally sets the
// X-Organization-ID scope header.
func adminCallWithOrg(t *testing.T, method, path string, payload any, organizationID string) (int, map[string]any) {
	t.Helper()
	return adminCallWithKey(t, method, path, payload, os.Getenv("ADMIN_API_KEY"), organizationID)
}

// adminCallWithKey performs an admin API request with an explicit admin API key.
func adminCallWithKey(t *testing.T, method, path string, payload any, apiKey, organizationID string) (int, map[string]any) {
	t.Helper()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, path, err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, strings.TrimRight(env("BASE_URL", "http://localhost:8080"), "/")+path, body)
	if err != nil {
		t.Fatalf("build %s %s: %v", method, path, err)
	}
	req.Header.Set("X-Admin-API-Key", apiKey)
	if organizationID != "" {
		req.Header.Set("X-Organization-ID", organizationID)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	decoded := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return resp.StatusCode, decoded
}

// TestOrganizationsAdminAPI covers the v2.0 organisation foundation: CRUD, tenant
// assignment to an organisation, and the "organisation still owns tenants" guard.
// It is skipped when no static admin key is configured (CI sets ADMIN_API_KEY).
func TestOrganizationsAdminAPI(t *testing.T) {
	if strings.TrimSpace(os.Getenv("ADMIN_API_KEY")) == "" {
		t.Skip("ADMIN_API_KEY is not set; skipping admin API e2e test")
	}

	db := openDatabase(t)
	seedFixtures(t, db)
	waitForReady(t, newClient())

	// The default organisation exists (created at startup or by the seed) and is listed.
	status, body := adminCall(t, http.MethodGet, "/admin/organizations?page=1&page_size=100", nil)
	if status != http.StatusOK {
		t.Fatalf("list organizations: status %d, body %v", status, body)
	}
	organizations, _ := body["data"].([]any)
	foundDefault := false
	for _, raw := range organizations {
		org, _ := raw.(map[string]any)
		if org["id"] == defaultOrganizationID {
			foundDefault = true
			break
		}
	}
	if !foundDefault {
		t.Fatalf("default organization %s is not in the list: %v", defaultOrganizationID, organizations)
	}

	// Validation: an empty name is rejected.
	if status, _ := adminCall(t, http.MethodPost, "/admin/organizations", map[string]any{"name": "   "}); status != http.StatusBadRequest {
		t.Fatalf("empty organization name: expected 400, got %d", status)
	}

	// Create an organisation and a tenant that belongs to it.
	orgName := "E2E Org " + strings.SplitN(strings.ReplaceAll(time.Now().Format(time.RFC3339Nano), ":", ""), ".", 2)[0]
	status, orgBody := adminCall(t, http.MethodPost, "/admin/organizations", map[string]any{
		"name":        orgName,
		"description": "Created by the e2e test",
	})
	if status != http.StatusCreated {
		t.Fatalf("create organization: status %d, body %v", status, orgBody)
	}
	orgID, _ := orgBody["id"].(string)
	if orgID == "" || orgBody["name"] != orgName {
		t.Fatalf("unexpected organization response: %v", orgBody)
	}
	t.Cleanup(func() {
		// Best-effort cleanup; the success path already deletes it through the API.
		_, _ = adminCall(t, http.MethodDelete, "/admin/organizations/"+orgID, nil)
	})

	status, tenantBody := adminCall(t, http.MethodPost, "/admin/tenants", map[string]any{
		"name":            "E2E Tenant for " + orgName,
		"organization_id": orgID,
	})
	if status != http.StatusCreated {
		t.Fatalf("create tenant: status %d, body %v", status, tenantBody)
	}
	tenantID, _ := tenantBody["id"].(string)
	if tenantID == "" || tenantBody["organization_id"] != orgID {
		t.Fatalf("tenant must carry the requested organization_id: %v", tenantBody)
	}

	// The tenant is counted and listed under its organisation.
	status, orgBody = adminCall(t, http.MethodGet, "/admin/organizations/"+orgID, nil)
	if status != http.StatusOK || orgBody["tenant_count"] != float64(1) {
		t.Fatalf("get organization: status %d, body %v", status, orgBody)
	}
	if status, _ := adminCall(t, http.MethodDelete, "/admin/organizations/"+orgID, nil); status != http.StatusConflict {
		t.Fatalf("deleting an organization with tenants: expected 409, got %d", status)
	}

	// With X-Organization-ID set, a tenant created without organization_id inherits the
	// active organization.
	status, tenant2Body := adminCallWithOrg(t, http.MethodPost, "/admin/tenants", map[string]any{
		"name": "E2E Tenant Two for " + orgName,
	}, orgID)
	if status != http.StatusCreated {
		t.Fatalf("create tenant with organization header: status %d, body %v", status, tenant2Body)
	}
	tenant2ID, _ := tenant2Body["id"].(string)
	if tenant2ID == "" || tenant2Body["organization_id"] != orgID {
		t.Fatalf("tenant must inherit the active organization: %v", tenant2Body)
	}

	// Listing tenants under the header returns only that organization's tenants.
	status, listBody := adminCallWithOrg(t, http.MethodGet, "/admin/tenants?page=1&page_size=100", nil, orgID)
	if status != http.StatusOK {
		t.Fatalf("list tenants with organization header: status %d, body %v", status, listBody)
	}
	listed, _ := listBody["data"].([]any)
	if len(listed) != 2 {
		t.Fatalf("expected exactly the 2 tenants of the new organization, got %v", listed)
	}
	for _, raw := range listed {
		tenant, _ := raw.(map[string]any)
		if tenant["organization_id"] != orgID {
			t.Fatalf("tenant list leaked another organization's tenant: %v", tenant)
		}
	}

	// Application endpoints respect the organization scope: the default app is invisible
	// from the new organization but visible under its own organization.
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/apps/"+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("app of another organization should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/apps/"+defaultAppID, nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("app in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodPost, "/admin/apps", map[string]any{
		"tenant_id": defaultTenant,
		"name":      "E2E App in wrong organization",
	}, orgID); status != http.StatusBadRequest {
		t.Fatalf("creating an app for another organization's tenant should be 400, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/tenants", nil, uuid.NewString()); status != http.StatusBadRequest {
		t.Fatalf("unknown organization header should be 400, got %d", status)
	}

	// User endpoints honour the same scope: the fresh organization has no users to export
	// and importing into the default organization's app is rejected before the upload.
	status, exportBody := adminCallWithOrg(t, http.MethodGet, "/admin/users/export?format=json&app_id="+defaultAppID, nil, orgID)
	if status != http.StatusOK {
		t.Fatalf("export users under organization header: status %d, body %v", status, exportBody)
	}
	if count, _ := exportBody["count"].(float64); count != 0 {
		t.Fatalf("fresh organization should export zero users, got %v", exportBody["count"])
	}
	status, importBody := adminCallWithOrg(t, http.MethodPost, "/admin/users/import?app_id="+defaultAppID, nil, orgID)
	if status != http.StatusBadRequest || !strings.Contains(importBody["error"].(string), "not found in the active organization") {
		t.Fatalf("import into another organization's app should be rejected: status %d, body %v", status, importBody)
	}

	// RBAC endpoints respect the scope for roles and user-role assignments; the global
	// permissions registry stays visible.
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/rbac/roles?app_id="+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("roles of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/rbac/roles?app_id="+defaultAppID, nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("roles in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodPost, "/admin/rbac/roles", map[string]any{
		"app_id": defaultAppID, "name": "e2e-scoped-role",
	}, orgID); status != http.StatusNotFound {
		t.Fatalf("creating a role in another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/rbac/user-roles?app_id="+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("user roles of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/rbac/user-roles?app_id="+defaultAppID, nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("user roles in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/rbac/permissions", nil, orgID); status != http.StatusOK {
		t.Fatalf("the global permissions registry should stay visible, got %d", status)
	}

	// Email, IP-rule and activity-log admin endpoints respect the org scope.
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/email-templates?app_id="+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("email templates of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/email-templates?app_id="+defaultAppID, nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("email templates in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/email-suppressions?app_id="+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("email suppressions of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/apps/"+defaultAppID+"/ip-rules", nil, orgID); status != http.StatusNotFound {
		t.Fatalf("IP rules of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/apps/"+defaultAppID+"/ip-rules", nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("IP rules in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/activity-logs", nil, orgID); status != http.StatusOK {
		t.Fatalf("activity logs under an organization header should be 200, got %d", status)
	}

	// Webhooks, OAuth provider config and OIDC clients respect the scope too.
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/webhooks/apps/"+defaultAppID, nil, orgID); status != http.StatusNotFound {
		t.Fatalf("webhooks of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/webhooks/apps/"+defaultAppID, nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("webhooks in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/webhooks/apps/"+defaultAppID+"/deliveries", nil, orgID); status != http.StatusNotFound {
		t.Fatalf("webhook deliveries of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/webhooks", nil, orgID); status != http.StatusOK {
		t.Fatalf("webhook list under an organization header should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodPost, "/admin/apps/"+defaultAppID+"/oauth-config", map[string]any{}, orgID); status != http.StatusNotFound {
		t.Fatalf("OAuth config of another organization's app should be 404, got %d", status)
	}

	// Organization admin membership: a super-admin creates a non-super org owner;
	// the sole owner cannot be removed; the membership is listed.
	adminSuffix := strings.ToLower(strings.ReplaceAll(uuid.NewString(), "-", ""))[:8]
	orgAdminUsername := "e2eorgadmin" + adminSuffix
	orgAdminEmail := orgAdminUsername + "@example.com"
	status, orgAdminBody := adminCall(t, http.MethodPost, "/admin/organizations/"+orgID+"/admins", map[string]any{
		"username": orgAdminUsername,
		"email":    orgAdminEmail,
		"password": "OrgAdmin!Pass12345",
		"role":     "owner",
	})
	if status != http.StatusCreated {
		t.Fatalf("create org admin: status %d, body %v", status, orgAdminBody)
	}
	orgAdminID, _ := orgAdminBody["admin_id"].(string)
	if orgAdminID == "" || orgAdminBody["role"] != "owner" || orgAdminBody["is_super_admin"] != false {
		t.Fatalf("unexpected org admin response: %v", orgAdminBody)
	}
	var orgAdminIsSuper bool
	if err := db.Raw("SELECT is_super_admin FROM admin_accounts WHERE id = ?", orgAdminID).Scan(&orgAdminIsSuper).Error; err != nil {
		t.Fatalf("read org admin super flag: %v", err)
	}
	if orgAdminIsSuper {
		t.Fatalf("org admin must not be a super-admin in the database")
	}
	t.Cleanup(func() {
		_ = db.Exec("DELETE FROM admin_org_memberships WHERE admin_id = ?", orgAdminID).Error
		_ = db.Exec("DELETE FROM admin_accounts WHERE username = ?", orgAdminUsername).Error
	})
	if status, _ := adminCall(t, http.MethodDelete, "/admin/organizations/"+orgID+"/admins/"+orgAdminID, nil); status != http.StatusConflict {
		t.Fatalf("removing the sole organization owner should be 409, got %d", status)
	}
	status, orgAdminsBody := adminCall(t, http.MethodGet, "/admin/organizations/"+orgID+"/admins", nil)
	if status != http.StatusOK {
		t.Fatalf("list org admins: status %d, body %v", status, orgAdminsBody)
	}
	if admins, _ := orgAdminsBody["admins"].([]any); len(admins) != 1 {
		t.Fatalf("expected exactly one org admin membership, got %v", orgAdminsBody["admins"])
	}

	// An organization-bound admin key implicitly targets its organization, rejects a
	// conflicting X-Organization-ID, and cannot use super-admin-only endpoints.
	orgKey := "e2e-org-key-" + uuid.NewString()
	keySum := sha256.Sum256([]byte(orgKey))
	keyHash := hex.EncodeToString(keySum[:])
	// This test exercises organisation scoping, not scope restrictions, so the key gets
	// the explicit unrestricted scope (empty scopes are denied since 1.3.1).
	if err := db.Exec(`INSERT INTO api_keys (key_type, name, key_hash, key_prefix, key_suffix, scopes, organization_id, is_revoked) VALUES ('admin', ?, ?, 'e2eorg', 'key', '*', ?, false)`,
		"E2E org-bound key", keyHash, orgID).Error; err != nil {
		t.Fatalf("insert org-bound admin key: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DELETE FROM api_keys WHERE key_hash = ?", keyHash).Error
	})
	status, scopedTenantsBody := adminCallWithKey(t, http.MethodGet, "/admin/tenants?page=1&page_size=100", nil, orgKey, "")
	if status != http.StatusOK {
		t.Fatalf("org-bound key list tenants: status %d, body %v", status, scopedTenantsBody)
	}
	scopedTenants, _ := scopedTenantsBody["data"].([]any)
	if len(scopedTenants) != 2 {
		t.Fatalf("org-bound key should see exactly the 2 tenants of its organization, got %v", scopedTenants)
	}
	for _, raw := range scopedTenants {
		tenant, _ := raw.(map[string]any)
		if tenant["organization_id"] != orgID {
			t.Fatalf("org-bound key leaked another organization's tenant: %v", tenant)
		}
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/tenants", nil, orgKey, defaultOrganizationID); status != http.StatusBadRequest {
		t.Fatalf("org-bound key with a conflicting organization header should be 400, got %d", status)
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/tenants", nil, orgKey, orgID); status != http.StatusOK {
		t.Fatalf("org-bound key with its own organization header should be 200, got %d", status)
	}
	for _, testCase := range []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodGet, "/admin/organizations", nil},
		{http.MethodPost, "/admin/rbac/permissions", map[string]any{"resource": "e2e", "action": "read"}},
		{http.MethodPost, "/admin/email-types", map[string]any{"code": "e2e_type", "name": "E2E Type"}},
	} {
		if status, _ := adminCallWithKey(t, testCase.method, testCase.path, testCase.body, orgKey, ""); status != http.StatusForbidden {
			t.Fatalf("org-bound key %s %s should be 403, got %d", testCase.method, testCase.path, status)
		}
	}
	// Organization-bound keys act as the owner-level credential for their own
	// organization's admin memberships (idempotent for an existing same-role member).
	if status, body := adminCallWithKey(t, http.MethodPost, "/admin/organizations/"+orgID+"/admins",
		map[string]any{"admin_id": orgAdminID, "role": "owner"}, orgKey, ""); status != http.StatusOK {
		t.Fatalf("org-bound key should manage its own org admins: status %d, body %v", status, body)
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/organizations/"+orgID+"/admins", nil, orgKey, ""); status != http.StatusOK {
		t.Fatalf("org-bound key should list its own org admins, got %d", status)
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/rbac/permissions", nil, orgKey, ""); status != http.StatusOK {
		t.Fatalf("org-bound key should read the permissions registry, got %d", status)
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/email-types", nil, orgKey, ""); status != http.StatusOK {
		t.Fatalf("org-bound key should read email types, got %d", status)
	}

	// Teams are org-scoped and their role grants are inherited by members. The temp user
	// is a current application-scoped user row until the org-level identity migration.
	teamSuffix := strings.ToLower(strings.ReplaceAll(uuid.NewString(), "-", ""))[:8]
	teamUserID := uuid.New()
	teamUserEmail := "e2eteamuser" + teamSuffix + "@example.com"
	if err := db.Exec(`INSERT INTO users (id, organization_id, email, name, created_at, updated_at) VALUES (?, ?, ?, 'Team E2E User', now(), now())`,
		teamUserID, defaultOrganizationID, teamUserEmail).Error; err != nil {
		t.Fatalf("insert team test user: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DELETE FROM team_members WHERE user_id = ?", teamUserID).Error
		_ = db.Exec("DELETE FROM user_app_memberships WHERE user_id = ?", teamUserID).Error
		_ = db.Exec("DELETE FROM users WHERE id = ?", teamUserID).Error
	})
	teamName := "E2E Team " + teamSuffix
	status, teamBody := adminCall(t, http.MethodPost, "/admin/teams", map[string]any{
		"name":            teamName,
		"description":     "Created by the e2e test",
		"organization_id": defaultOrganizationID,
	})
	if status != http.StatusCreated {
		t.Fatalf("create team: status %d, body %v", status, teamBody)
	}
	teamID, _ := teamBody["id"].(string)
	if teamID == "" || teamBody["organization_id"] != defaultOrganizationID {
		t.Fatalf("unexpected team response: %v", teamBody)
	}
	t.Cleanup(func() {
		_, _ = adminCall(t, http.MethodDelete, "/admin/teams/"+teamID, nil)
	})
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/teams/"+teamID, nil, orgKey, ""); status != http.StatusNotFound {
		t.Fatalf("org-bound key should not see another organization's team, got %d", status)
	}
	if status, _ := adminCallWithKey(t, http.MethodGet, "/admin/users/"+teamUserID.String()+"/memberships", nil, orgKey, ""); status != http.StatusNotFound {
		t.Fatalf("org-bound key should not manage another organization's user access, got %d", status)
	}
	if status, _ := adminCall(t, http.MethodPost, "/admin/teams/"+teamID+"/members", map[string]any{"user_id": teamUserID.String()}); status != http.StatusCreated {
		t.Fatalf("add team member: expected 201, got %d", status)
	}
	rbacRepo := rbacpkg.NewRepository(db)
	rolesBefore, err := rbacRepo.GetUserRoleNames(defaultAppID, teamUserID.String())
	if err != nil {
		t.Fatalf("read roles before team grant: %v", err)
	}
	if len(rolesBefore) != 0 {
		t.Fatalf("temp user should have no roles before the team grant, got %v", rolesBefore)
	}
	var memberRoleID string
	if err := db.Raw("SELECT id::text FROM roles WHERE app_id = ? AND name = 'member'", defaultAppID).Scan(&memberRoleID).Error; err != nil || memberRoleID == "" {
		t.Fatalf("lookup member role: %v", err)
	}
	if status, body := adminCall(t, http.MethodPost, "/admin/teams/"+teamID+"/roles", map[string]any{
		"app_id": defaultAppID, "role_id": memberRoleID,
	}); status != http.StatusCreated {
		t.Fatalf("grant team role: status %d, body %v", status, body)
	}
	rolesAfter, err := rbacRepo.GetUserRoleNames(defaultAppID, teamUserID.String())
	if err != nil || !containsString(rolesAfter, "member") {
		t.Fatalf("team role should be inherited: roles=%v err=%v", rolesAfter, err)
	}
	permsAfter, err := rbacRepo.GetUserPermissions(defaultAppID, teamUserID.String())
	if err != nil || !containsString(permsAfter, "settings:read") {
		t.Fatalf("team permissions should be inherited: perms=%v err=%v", permsAfter, err)
	}
	// Effective access lists team-derived access; a direct membership can be granted and
	// revoked without removing the inherited team access.
	status, membershipsBody := adminCall(t, http.MethodGet, "/admin/users/"+teamUserID.String()+"/memberships", nil)
	if status != http.StatusOK {
		t.Fatalf("list user memberships: status %d, body %v", status, membershipsBody)
	}
	if teamAccess, _ := membershipsBody["team_access"].([]any); len(teamAccess) != 1 {
		t.Fatalf("expected one team-derived access entry, got %v", membershipsBody["team_access"])
	}
	if status, body := adminCall(t, http.MethodPost, "/admin/users/"+teamUserID.String()+"/memberships", map[string]any{"app_id": defaultAppID}); status != http.StatusCreated {
		t.Fatalf("grant direct membership: status %d, body %v", status, body)
	}
	status, membershipsBody = adminCall(t, http.MethodGet, "/admin/users/"+teamUserID.String()+"/memberships", nil)
	if status != http.StatusOK {
		t.Fatalf("list user memberships after grant: status %d, body %v", status, membershipsBody)
	}
	if memberships, _ := membershipsBody["memberships"].([]any); len(memberships) != 1 {
		t.Fatalf("expected one direct membership, got %v", membershipsBody["memberships"])
	}
	if status, _ := adminCall(t, http.MethodDelete, "/admin/users/"+teamUserID.String()+"/memberships/"+defaultAppID, nil); status != http.StatusNoContent {
		t.Fatalf("revoke direct membership: expected 204, got %d", status)
	}
	status, membershipsBody = adminCall(t, http.MethodGet, "/admin/users/"+teamUserID.String()+"/memberships", nil)
	if status != http.StatusOK {
		t.Fatalf("list user memberships after revoke: status %d, body %v", status, membershipsBody)
	}
	if memberships, _ := membershipsBody["memberships"].([]any); len(memberships) != 0 {
		t.Fatalf("expected direct membership to be removed, got %v", membershipsBody["memberships"])
	}
	if teamAccess, _ := membershipsBody["team_access"].([]any); len(teamAccess) != 1 {
		t.Fatalf("team-derived access should remain after direct revocation, got %v", membershipsBody["team_access"])
	}
	status, teamMembersBody := adminCall(t, http.MethodGet, "/admin/teams/"+teamID+"/members", nil)
	if status != http.StatusOK {
		t.Fatalf("list team members: status %d, body %v", status, teamMembersBody)
	}
	if members, _ := teamMembersBody["members"].([]any); len(members) != 1 {
		t.Fatalf("expected one team member, got %v", teamMembersBody["members"])
	}
	if status, _ := adminCall(t, http.MethodDelete, "/admin/teams/"+teamID, nil); status != http.StatusNoContent {
		t.Fatalf("delete team: expected 204, got %d", status)
	}

	// Rename the organisation; the update is reflected in the response.
	status, orgBody = adminCall(t, http.MethodPut, "/admin/organizations/"+orgID, map[string]any{
		"name":        orgName + " renamed",
		"description": "Updated by the e2e test",
	})
	if status != http.StatusOK || orgBody["name"] != orgName+" renamed" {
		t.Fatalf("update organization: status %d, body %v", status, orgBody)
	}

	// Remove the test tenants (the admin API has no tenant delete endpoint yet), then the
	// organisation can be deleted.
	for _, id := range []string{tenantID, tenant2ID} {
		if err := db.Exec("DELETE FROM tenants WHERE id = ?", id).Error; err != nil {
			t.Fatalf("delete test tenant %s: %v", id, err)
		}
	}
	if status, body := adminCall(t, http.MethodDelete, "/admin/organizations/"+orgID, nil); status != http.StatusNoContent {
		t.Fatalf("delete empty organization: status %d, body %v", status, body)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
