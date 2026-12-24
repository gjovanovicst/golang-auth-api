package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func renderTemplateForTest(t *testing.T, name string, data interface{}) string {
	t.Helper()

	renderer, err := NewRenderer()
	if err != nil {
		t.Fatalf("failed to build renderer: %v", err)
	}
	tmpl, ok := renderer.templates[name]
	if !ok {
		t.Fatalf("%s template is not registered", name)
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		t.Fatalf("failed to render %s: %v", name, err)
	}
	return buf.String()
}

func TestOrganizationTemplates(t *testing.T) {
	now := time.Now()
	orgID := uuid.NewString()
	orgList := renderTemplateForTest(t, "organization_list", map[string]interface{}{
		"Organizations": []struct {
			ID          uuid.UUID
			Name        string
			Description string
			TenantCount int64
			CreatedAt   time.Time
			UpdatedAt   time.Time
		}{
			{ID: uuid.MustParse(orgID), Name: "Acme Corporation", Description: "Main org", TenantCount: 2, CreatedAt: now, UpdatedAt: now},
		},
		"Page": 1, "TotalPages": 2, "Total": 1,
	})
	for _, want := range []string{"Acme Corporation", "Main org", "2 tenants", "/gui/organizations/" + orgID + "/edit", "/gui/organizations/list?page="} {
		if !strings.Contains(orgList, want) {
			t.Fatalf("organization list is missing %q", want)
		}
	}

	orgForm := renderTemplateForTest(t, "organization_form", map[string]interface{}{
		"ID": "", "Name": "", "Description": "",
	})
	for _, want := range []string{"Create Organization", `hx-post="/gui/organizations"`, `name="name"`, `name="description"`} {
		if !strings.Contains(orgForm, want) {
			t.Fatalf("organization create form is missing %q", want)
		}
	}

	orgFormEdit := renderTemplateForTest(t, "organization_form", map[string]interface{}{
		"ID": orgID, "Name": "Acme", "Description": "Main",
	})
	for _, want := range []string{"Edit Organization", `hx-put="/gui/organizations/` + orgID + `"`} {
		if !strings.Contains(orgFormEdit, want) {
			t.Fatalf("organization edit form is missing %q", want)
		}
	}

	blockedDelete := renderTemplateForTest(t, "organization_delete_confirm", map[string]interface{}{
		"ID": orgID, "Name": "Acme", "TenantCount": int64(3),
	})
	if !strings.Contains(blockedDelete, "still owns 3 tenants") || strings.Contains(blockedDelete, "hx-delete=") {
		t.Fatalf("organization delete must be blocked while tenants exist:\n%s", blockedDelete)
	}

	allowedDelete := renderTemplateForTest(t, "organization_delete_confirm", map[string]interface{}{
		"ID": orgID, "Name": "Acme", "TenantCount": int64(0),
	})
	if !strings.Contains(allowedDelete, `hx-delete="/gui/organizations/`+orgID+`"`) {
		t.Fatalf("empty organization should be deletable:\n%s", allowedDelete)
	}

	// Tenant form: the owning organization is read-only on create and edit; switching is
	// done with the organization selector on the tenancy pages.
	tenantFormCreate := renderTemplateForTest(t, "tenant_form", map[string]interface{}{
		"ID": "", "Name": "", "OrganizationName": "Acme Corporation",
	})
	if !strings.Contains(tenantFormCreate, `value="Acme Corporation" disabled`) || strings.Contains(tenantFormCreate, `name="organization_id"`) {
		t.Fatalf("tenant create form should show the active organization read-only:\n%s", tenantFormCreate)
	}

	tenantFormEdit := renderTemplateForTest(t, "tenant_form", map[string]interface{}{
		"ID": uuid.NewString(), "Name": "Tenant", "OrganizationName": "Acme Corporation",
	})
	if !strings.Contains(tenantFormEdit, `value="Acme Corporation" disabled`) || strings.Contains(tenantFormEdit, `name="organization_id"`) {
		t.Fatalf("tenant edit form should show the organization read-only:\n%s", tenantFormEdit)
	}

	// Organization selector: marks the active organization and writes the gui_active_org
	// cookie when changed.
	switcher := renderTemplateForTest(t, "org_switcher", map[string]interface{}{
		"Organizations": []struct {
			ID   uuid.UUID
			Name string
		}{
			{ID: uuid.MustParse("00000000-0000-0000-0000-000000000001"), Name: "Default Organization"},
			{ID: uuid.MustParse(orgID), Name: "Acme Corporation"},
		},
		"ActiveOrganizationID":   orgID,
		"ActiveOrganizationName": "Acme Corporation",
	})
	if !strings.Contains(switcher, `value="`+orgID+`" selected>Acme Corporation`) || !strings.Contains(switcher, "gui_active_org") {
		t.Fatalf("organization switcher should select the active organization:\n%s", switcher)
	}

	// Tenant list shows the owning organization.
	tenantList := renderTemplateForTest(t, "tenant_list", map[string]interface{}{
		"Tenants": []struct {
			ID               uuid.UUID
			OrganizationID   uuid.UUID
			OrganizationName string
			Name             string
			AppCount         int64
			CreatedAt        time.Time
			UpdatedAt        time.Time
		}{
			{ID: uuid.New(), OrganizationID: uuid.MustParse(orgID), OrganizationName: "Acme Corporation", Name: "Tenant One", AppCount: 1, CreatedAt: now, UpdatedAt: now},
		},
		"Page": 1, "TotalPages": 1, "Total": 1,
	})
	for _, want := range []string{"Acme Corporation", "Tenant One", "1 app"} {
		if !strings.Contains(tenantList, want) {
			t.Fatalf("tenant list is missing %q", want)
		}
	}
}
