package scim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSCIMRouteInventory keeps the client's paths aligned with the server route table in
// cmd/api/main.go. Skip in a published standalone module checkout where the server file
// is absent; repository CI always runs it.
func TestSCIMRouteInventory(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "cmd", "api", "main.go")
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
		{"/scim/v2/ServiceProviderConfig", "GET"},
		{"/scim/v2/ResourceTypes", "GET"},
		{"/scim/v2/Schemas", "GET"},
		{"/scim/v2/Users", "GET"},
		{"/scim/v2/Users", "POST"},
		{"/scim/v2/Users/.search", "POST"},
		{"/scim/v2/Users/:id", "GET"},
		{"/scim/v2/Users/:id", "PUT"},
		{"/scim/v2/Users/:id", "PATCH"},
		{"/scim/v2/Users/:id", "DELETE"},
		{"/scim/v2/Groups", "GET"},
		{"/scim/v2/Groups", "POST"},
		{"/scim/v2/Groups/.search", "POST"},
		{"/scim/v2/Groups/:id", "GET"},
		{"/scim/v2/Groups/:id", "PUT"},
		{"/scim/v2/Groups/:id", "PATCH"},
		{"/scim/v2/Groups/:id", "DELETE"},
	}
	for _, route := range routes {
		// scimGroup is mounted under /scim/v2 in cmd/api/main.go.
		groupPath := strings.TrimPrefix(route.path, "/scim/v2")
		marker := fmt.Sprintf("scimGroup.%s(%q", route.method, groupPath)
		if !strings.Contains(string(source), marker) {
			t.Errorf("server route table is missing %s %s", route.method, route.path)
		}
	}
}
