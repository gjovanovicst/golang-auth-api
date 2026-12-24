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
)

// adminCall performs an admin API request with the static ADMIN_API_KEY.
func adminCall(t *testing.T, method, path string, payload any) (int, map[string]any) {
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

	// Rename the organisation; the update is reflected in the response.
	status, orgBody = adminCall(t, http.MethodPut, "/admin/organizations/"+orgID, map[string]any{
		"name":        orgName + " renamed",
		"description": "Updated by the e2e test",
	})
	if status != http.StatusOK || orgBody["name"] != orgName+" renamed" {
		t.Fatalf("update organization: status %d, body %v", status, orgBody)
	}

	// Remove the test tenant (the admin API has no tenant delete endpoint yet), then the
	// organisation can be deleted.
	if err := db.Exec("DELETE FROM tenants WHERE id = ?", tenantID).Error; err != nil {
		t.Fatalf("delete test tenant: %v", err)
	}
	if status, body := adminCall(t, http.MethodDelete, "/admin/organizations/"+orgID, nil); status != http.StatusNoContent {
		t.Fatalf("delete empty organization: status %d, body %v", status, body)
	}
}
