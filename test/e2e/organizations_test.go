//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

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
	req.Header.Set("X-Admin-API-Key", os.Getenv("ADMIN_API_KEY"))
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
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/oidc/apps/"+defaultAppID+"/clients", nil, orgID); status != http.StatusNotFound {
		t.Fatalf("OIDC clients of another organization's app should be 404, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodGet, "/admin/oidc/apps/"+defaultAppID+"/clients", nil, defaultOrganizationID); status != http.StatusOK {
		t.Fatalf("OIDC clients in the active organization should be 200, got %d", status)
	}
	if status, _ := adminCallWithOrg(t, http.MethodPost, "/admin/apps/"+defaultAppID+"/oauth-config", map[string]any{}, orgID); status != http.StatusNotFound {
		t.Fatalf("OAuth config of another organization's app should be 404, got %d", status)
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
