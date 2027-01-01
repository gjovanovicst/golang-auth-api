package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type fakeOrganizationLookup struct {
	organizations map[string]*models.Organization
	defaultOrg    *models.Organization
}

func (f *fakeOrganizationLookup) GetOrganizationByID(id string) (*models.Organization, error) {
	if organization, ok := f.organizations[id]; ok {
		return organization, nil
	}
	if id == models.DefaultOrganizationID && f.defaultOrg != nil {
		return f.defaultOrg, nil
	}
	return nil, http.ErrNotSupported
}

func newOrgLookup() (*fakeOrganizationLookup, uuid.UUID) {
	orgID := uuid.New()
	defaultOrg := &models.Organization{ID: uuid.MustParse(models.DefaultOrganizationID), Name: "Default Organization"}
	return &fakeOrganizationLookup{
		defaultOrg: defaultOrg,
		organizations: map[string]*models.Organization{
			models.DefaultOrganizationID: defaultOrg,
			orgID.String():               {ID: orgID, Name: "Acme"},
		},
	}, orgID
}

func TestGUIOrgMiddlewareResolvesCookieAndFallsBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lookup, orgID := newOrgLookup()

	cases := []struct {
		name        string
		cookie      string
		super       bool
		wantStatus  int
		wantOrgID   uuid.UUID
		wantOrgName string
		requestPath string
	}{
		{"default without cookie", "", true, http.StatusOK, uuid.MustParse(models.DefaultOrganizationID), "Default Organization", "/gui/tenants"},
		{"selected cookie", orgID.String(), true, http.StatusOK, orgID, "Acme", "/gui/tenants"},
		{"stale cookie falls back", uuid.NewString(), true, http.StatusOK, uuid.MustParse(models.DefaultOrganizationID), "Default Organization", "/gui/applications"},
		{"non-super admin denied", orgID.String(), false, http.StatusForbidden, uuid.Nil, "", "/gui/tenants"},
		{"non-super admin account page allowed", "", false, http.StatusOK, uuid.MustParse(models.DefaultOrganizationID), "Default Organization", "/gui/my-account"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			router := gin.New()
			router.HTMLRender = guiRenderer(t)
			var gotOrgID uuid.UUID
			var gotOrgName string
			router.Use(func(c *gin.Context) {
				c.Set(web.GUISuperAdminKey, testCase.super)
				c.Next()
			}, GUIOrgMiddleware(lookup))
			router.GET(testCase.requestPath, func(c *gin.Context) {
				if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
					gotOrgID, _ = raw.(uuid.UUID)
				}
				if raw, ok := c.Get(web.ActiveOrganizationNameKey); ok {
					gotOrgName, _ = raw.(string)
				}
				c.Status(http.StatusOK)
			})

			request := httptest.NewRequest(http.MethodGet, testCase.requestPath, nil)
			if testCase.cookie != "" {
				request.AddCookie(&http.Cookie{Name: web.AdminActiveOrgCookie, Value: testCase.cookie})
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, testCase.wantStatus)
			}
			if recorder.Code != http.StatusOK {
				return
			}
			if gotOrgID != testCase.wantOrgID || gotOrgName != testCase.wantOrgName {
				t.Fatalf("context org = %s (%q), want %s (%q)", gotOrgID, gotOrgName, testCase.wantOrgID, testCase.wantOrgName)
			}
		})
	}
}

type fakeMembershipLookup struct {
	*fakeOrganizationLookup
	memberships map[uuid.UUID][]models.AdminOrgMembership
}

func (f *fakeMembershipLookup) ListAdminOrgMemberships(adminID uuid.UUID) ([]models.AdminOrgMembership, error) {
	return f.memberships[adminID], nil
}

func guiRenderer(t *testing.T) *web.Renderer {
	t.Helper()
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	return renderer
}

func runOrgAdminGUIRequest(t *testing.T, lookup OrganizationLookup, adminID uuid.UUID, path, cookie string) (int, uuid.UUID, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.HTMLRender = guiRenderer(t)
	var gotOrg uuid.UUID
	var gotRole string
	router.Use(func(c *gin.Context) {
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIAdminIDKey, adminID.String())
		c.Next()
	}, GUIOrgMiddleware(lookup))
	router.GET(path, func(c *gin.Context) {
		if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
			gotOrg, _ = raw.(uuid.UUID)
		}
		gotRole = c.GetString(web.GUIOrgRoleKey)
		c.Status(http.StatusOK)
	})

	request := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != "" {
		request.AddCookie(&http.Cookie{Name: web.AdminActiveOrgCookie, Value: cookie})
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder.Code, gotOrg, gotRole
}

func TestGUIOrgMiddlewareOrgAdminAccess(t *testing.T) {
	base, acmeID := newOrgLookup()
	defaultID := uuid.MustParse(models.DefaultOrganizationID)
	adminID := uuid.New()
	lookup := &fakeMembershipLookup{
		fakeOrganizationLookup: base,
		memberships: map[uuid.UUID][]models.AdminOrgMembership{
			adminID: {{AdminID: adminID, OrganizationID: acmeID, Role: "admin"}},
		},
	}
	ownerID := uuid.New()
	ownerLookup := &fakeMembershipLookup{
		fakeOrganizationLookup: base,
		memberships: map[uuid.UUID][]models.AdminOrgMembership{
			ownerID: {{AdminID: ownerID, OrganizationID: defaultID, Role: "owner"}},
		},
	}

	if status, org, role := runOrgAdminGUIRequest(t, lookup, adminID, "/gui/tenants", ""); status != http.StatusOK || org != acmeID || role != "admin" {
		t.Fatalf("org admin scoped page: status=%d org=%s role=%q", status, org, role)
	}
	if status, org, role := runOrgAdminGUIRequest(t, lookup, adminID, "/gui/tenants", defaultID.String()); status != http.StatusOK || org != acmeID || role != "admin" {
		t.Fatalf("non-member cookie should fall back to a membership: status=%d org=%s role=%q", status, org, role)
	}
	for _, path := range []string{"/gui/settings", "/gui/organizations", "/gui/permissions", "/gui/email-types", "/gui/monitoring", "/gui/admins"} {
		if status, _, _ := runOrgAdminGUIRequest(t, lookup, adminID, path, ""); status != http.StatusForbidden {
			t.Fatalf("org admin %s: status=%d, want 403", path, status)
		}
	}
	if status, org, role := runOrgAdminGUIRequest(t, ownerLookup, ownerID, "/gui/admins", ""); status != http.StatusOK || org != defaultID || role != "owner" {
		t.Fatalf("org owner admin page: status=%d org=%s role=%q", status, org, role)
	}
	if status, _, _ := runOrgAdminGUIRequest(t, ownerLookup, ownerID, "/gui/settings", ""); status != http.StatusForbidden {
		t.Fatalf("org owner settings: status=%d, want 403", status)
	}
	if status, _, _ := runOrgAdminGUIRequest(t, &fakeMembershipLookup{fakeOrganizationLookup: base}, adminID, "/gui/tenants", ""); status != http.StatusForbidden {
		t.Fatalf("admin without membership: status=%d, want 403", status)
	}
	if status, _, _ := runOrgAdminGUIRequest(t, &fakeMembershipLookup{fakeOrganizationLookup: base}, adminID, "/gui/my-account", ""); status != http.StatusOK {
		t.Fatalf("admin without membership personal page: status=%d, want 200", status)
	}
}

func TestAdminOrgMiddlewareOrgBoundKeyImplicitScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lookup, orgID := newOrgLookup()

	run := func(keyOrg uuid.UUID, header string) (int, uuid.UUID) {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set(web.ApiKeyOrganizationIDKey, keyOrg)
			c.Next()
		}, AdminOrgMiddleware(lookup))
		var got uuid.UUID
		router.GET("/admin/tenants", func(c *gin.Context) {
			if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
				got, _ = raw.(uuid.UUID)
			}
			c.Status(http.StatusOK)
		})
		request := httptest.NewRequest(http.MethodGet, "/admin/tenants", nil)
		if header != "" {
			request.Header.Set(web.AdminOrganizationHeader, header)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, got
	}

	if status, got := run(orgID, ""); status != http.StatusOK || got != orgID {
		t.Fatalf("org-bound key without header: status=%d org=%s", status, got)
	}
	if status, got := run(orgID, orgID.String()); status != http.StatusOK || got != orgID {
		t.Fatalf("org-bound key with matching header: status=%d org=%s", status, got)
	}
	if status, _ := run(orgID, uuid.NewString()); status != http.StatusBadRequest {
		t.Fatalf("org-bound key with conflicting header: status=%d, want 400", status)
	}
}

func TestAdminOrgMiddlewareSetsHeaderScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lookup, orgID := newOrgLookup()

	run := func(header string) (int, uuid.UUID) {
		router := gin.New()
		router.Use(AdminOrgMiddleware(lookup))
		var got uuid.UUID
		router.GET("/admin/tenants", func(c *gin.Context) {
			if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
				got, _ = raw.(uuid.UUID)
			}
			c.Status(http.StatusOK)
		})
		request := httptest.NewRequest(http.MethodGet, "/admin/tenants", nil)
		if header != "" {
			request.Header.Set(web.AdminOrganizationHeader, header)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, got
	}

	if status, got := run(""); status != http.StatusOK || got != uuid.Nil {
		t.Fatalf("no header: status=%d org=%s", status, got)
	}
	if status, got := run(orgID.String()); status != http.StatusOK || got != orgID {
		t.Fatalf("valid header: status=%d org=%s", status, got)
	}
	if status, _ := run(uuid.NewString()); status != http.StatusBadRequest {
		t.Fatalf("unknown header: status=%d, want 400", status)
	}
}
