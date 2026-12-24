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
