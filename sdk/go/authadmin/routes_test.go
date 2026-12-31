package authadmin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAdminRouteInventory keeps the client's admin paths aligned with the server route
// table in cmd/api/main.go. The test is skipped in a published standalone SDK checkout,
// where the server file is absent; the repository CI runs it.
func TestAdminRouteInventory(t *testing.T) {
	path := filepath.Join("..", "..", "..", "cmd", "api", "main.go")
	source, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("server route table not present in this checkout")
		}
		t.Fatalf("read server route table: %v", err)
	}
	routes := []struct {
		path   string
		method string
	}{
		{"/admin/organizations", "POST"},
		{"/admin/organizations", "GET"},
		{"/admin/organizations/:id", "GET"},
		{"/admin/organizations/:id", "PUT"},
		{"/admin/organizations/:id", "DELETE"},
		{"/admin/organizations/:id/admins", "GET"},
		{"/admin/organizations/:id/admins", "POST"},
		{"/admin/organizations/:id/admins/:admin_id", "PUT"},
		{"/admin/organizations/:id/admins/:admin_id", "DELETE"},
		{"/admin/teams", "GET"},
		{"/admin/teams", "POST"},
		{"/admin/teams/:id", "GET"},
		{"/admin/teams/:id", "PUT"},
		{"/admin/teams/:id", "DELETE"},
		{"/admin/teams/:id/members", "GET"},
		{"/admin/teams/:id/members", "POST"},
		{"/admin/teams/:id/members/:user_id", "DELETE"},
		{"/admin/teams/:id/roles", "GET"},
		{"/admin/teams/:id/roles", "POST"},
		{"/admin/teams/:id/roles/:app_id/:role_id", "DELETE"},
		{"/admin/users/export", "GET"},
		{"/admin/users/import", "POST"},
		{"/admin/users/:id/memberships", "GET"},
		{"/admin/users/:id/memberships", "POST"},
		{"/admin/users/:id/memberships/:app_id", "DELETE"},
		{"/admin/users/:id/trusted-devices", "GET"},
		{"/admin/users/:id/trusted-devices", "DELETE"},
		{"/admin/users/:id/trusted-devices/:device_id", "DELETE"},
		{"/admin/scim-tokens", "GET"},
		{"/admin/scim-tokens", "POST"},
		{"/admin/scim-tokens/:id/rotate", "POST"},
		{"/admin/scim-tokens/:id", "DELETE"},
		{"/admin/webhooks", "GET"},
		{"/admin/webhooks/apps/:app_id", "GET"},
		{"/admin/webhooks/apps/:app_id", "POST"},
		{"/admin/webhooks/:id/toggle", "PUT"},
		{"/admin/webhooks/:id", "DELETE"},
		{"/admin/webhooks/:id/rotate", "POST"},
		{"/admin/webhooks/:id/deliveries", "GET"},
		{"/admin/webhooks/apps/:app_id/deliveries", "GET"},
		{"/admin/webhooks/deliveries/:id/redeliver", "POST"},
		{"/admin/webhooks/:id/redeliver-failed", "POST"},
	}
	for _, route := range routes {
		// adminRoutes is mounted under /admin in cmd/api/main.go; route table paths are
		// relative to that group.
		groupPath := strings.TrimPrefix(route.path, "/admin")
		marker := fmt.Sprintf("adminRoutes.%s(%q", route.method, groupPath)
		if !strings.Contains(string(source), marker) {
			t.Errorf("server route table is missing %s %s", route.method, route.path)
		}
	}
}
