package audit

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type recordedEntry struct {
	appID     uuid.UUID
	eventType string
	ipAddress string
	userAgent string
	details   map[string]interface{}
}

func captureEntries(t *testing.T) *[]recordedEntry {
	t.Helper()

	entries := &[]recordedEntry{}
	original := logActivity
	logActivity = func(appID uuid.UUID, eventType, ipAddress, userAgent string, details map[string]interface{}) {
		copied := make(map[string]interface{}, len(details))
		for key, value := range details {
			copied[key] = value
		}
		*entries = append(*entries, recordedEntry{
			appID:     appID,
			eventType: eventType,
			ipAddress: ipAddress,
			userAgent: userAgent,
			details:   copied,
		})
	}
	t.Cleanup(func() { logActivity = original })
	return entries
}

func TestAdminActionRecordsDetails(t *testing.T) {
	entries := captureEntries(t)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPut, "/gui/applications/app-1", nil)
	c.Set(web.GUIAdminUsernameKey, "alice")

	appID := uuid.New()
	AdminAction(c, "application.update", appID, "/gui/applications/"+appID.String(), map[string]interface{}{"status": 200})

	if len(*entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(*entries))
	}
	entry := (*entries)[0]
	if entry.eventType != EventAdminAction {
		t.Fatalf("event type: got %q", entry.eventType)
	}
	if entry.appID != appID {
		t.Fatalf("app id: got %s, want %s", entry.appID, appID)
	}
	if entry.details["admin"] != "alice" || entry.details["action"] != "application.update" || entry.details["via"] != "gui" {
		t.Fatalf("unexpected details: %v", entry.details)
	}
	if entry.details["target"] != "/gui/applications/"+appID.String() {
		t.Fatalf("target: %v", entry.details["target"])
	}
	if entry.details["app_id"] != appID.String() {
		t.Fatalf("app_id detail: %v", entry.details["app_id"])
	}
}

func TestAdminActionDefaultsForAPIAndGlobalOperations(t *testing.T) {
	entries := captureEntries(t)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/admin/tenants", nil)

	AdminAction(c, "tenant.create", uuid.Nil, "/admin/tenants", nil)

	if len(*entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(*entries))
	}
	entry := (*entries)[0]
	if entry.appID.String() != DefaultAppID {
		t.Fatalf("global operation must use the default application, got %s", entry.appID)
	}
	if entry.details["admin"] != "admin-api" || entry.details["via"] != "api" {
		t.Fatalf("API actor/via: %v", entry.details)
	}
}

func TestAdminActionIncludesActiveOrganization(t *testing.T) {
	entries := captureEntries(t)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/admin/tenants", nil)
	organizationID := uuid.New()
	c.Set(web.ActiveOrganizationIDKey, organizationID)
	appID := uuid.New()

	AdminAction(c, "tenant.create", appID, "/admin/tenants", nil)

	if len(*entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(*entries))
	}
	if (*entries)[0].details["organization_id"] != organizationID.String() {
		t.Fatalf("organization_id detail: %v", (*entries)[0].details["organization_id"])
	}
}

func TestAdminSSOActionUsesSafeSurface(t *testing.T) {
	entries := captureEntries(t)
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/auth/sso/oidc/callback", nil)

	AdminSSOAction(c, "admin_sso.login", "alice", map[string]interface{}{"provider_id": "provider-1"})

	if len(*entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(*entries))
	}
	entry := (*entries)[0]
	if entry.eventType != EventAdminAction || entry.appID.String() != DefaultAppID {
		t.Fatalf("event/app=(%q,%s)", entry.eventType, entry.appID)
	}
	if entry.details["admin"] != "alice" || entry.details["via"] != "gui" ||
		entry.details["surface"] != "admin-sso" || entry.details["action"] != "admin_sso.login" {
		t.Fatalf("unexpected details: %v", entry.details)
	}
	if entry.details["target"] != "/auth/sso/oidc/callback" {
		t.Fatalf("target: %v", entry.details["target"])
	}
}

func TestAdminMutationMiddlewareSkipsStepUpRejectedRequest(t *testing.T) {
	entries := captureEntries(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.GUIAdminUsernameKey, "alice")
		c.Set(web.AdminStepUpFailureKey, true)
		c.Next()
	}, AdminMutationMiddleware())
	router.POST("/gui/protected", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/gui/step-up")
	})
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/gui/protected", nil))
	if len(*entries) != 0 {
		t.Fatalf("step-up rejection should use its own audit entry, got %+v", *entries)
	}
}

func TestAdminMutationMiddlewareAuditsEachArea(t *testing.T) {
	gin.SetMode(gin.TestMode)
	appID := uuid.New()
	orgID := uuid.NewString()

	cases := []struct {
		name      string
		method    string
		path      string
		route     string
		wantAudit bool
		wantAppID string
		wantActor string
		wantVia   string
		status    int
	}{
		{"application update", http.MethodPut, "/gui/applications/" + appID.String(), "/gui/applications/:id", true, appID.String(), "alice", "gui", 200},
		{"user toggle", http.MethodPut, "/gui/users/u-1/toggle", "/gui/users/:id/toggle", true, DefaultAppID, "alice", "gui", 200},
		{"user import", http.MethodPost, "/gui/users/import", "/gui/users/import", true, DefaultAppID, "alice", "gui", 200},
		{"ip rule create", http.MethodPost, "/gui/ip-rules", "/gui/ip-rules", true, DefaultAppID, "alice", "gui", 200},
		{"ip rule delete", http.MethodDelete, "/gui/ip-rules/rule-1", "/gui/ip-rules/:id", true, DefaultAppID, "alice", "gui", 200},
		{"api key create", http.MethodPost, "/gui/api-keys", "/gui/api-keys", true, DefaultAppID, "alice", "gui", 200},
		{"setting update", http.MethodPut, "/gui/settings/JWT_SECRET", "/gui/settings/:key", true, DefaultAppID, "alice", "gui", 200},
		{"email server create", http.MethodPost, "/gui/email-servers", "/gui/email-servers", true, DefaultAppID, "alice", "gui", 200},
		{"email suppression delete", http.MethodDelete, "/gui/email-suppressions/s-1", "/gui/email-suppressions/:id", true, DefaultAppID, "alice", "gui", 200},
		{"oidc client create", http.MethodPost, "/gui/oidc-clients/import", "/gui/oidc-clients/import", true, DefaultAppID, "alice", "gui", 200},
		{"oidc rotate secret", http.MethodPost, "/gui/oidc-clients/c-1/rotate-secret", "/gui/oidc-clients/:id/rotate-secret", true, DefaultAppID, "alice", "gui", 200},
		{"saml sp create", http.MethodPost, "/gui/saml-idp/service-providers", "/gui/saml-idp/service-providers", true, DefaultAppID, "alice", "gui", 200},
		{"enterprise sso provider delete", http.MethodDelete, "/gui/sso/providers/provider-1", "/gui/sso/providers/:provider_id", true, DefaultAppID, "alice", "gui", 200},
		{"admin sso link start", http.MethodPost, "/gui/my-account/sso/link", "/gui/my-account/sso/link", true, DefaultAppID, "alice", "gui", 200},
		{"admin sso link toggle", http.MethodPost, "/gui/my-account/sso/links/link-1/toggle", "/gui/my-account/sso/links/:id/toggle", true, DefaultAppID, "alice", "gui", 200},
		{"admin sso link delete", http.MethodPost, "/gui/my-account/sso/links/link-1/delete", "/gui/my-account/sso/links/:id/delete", true, DefaultAppID, "alice", "gui", 200},
		{"scim target create", http.MethodPost, "/gui/scim/targets", "/gui/scim/targets", true, DefaultAppID, "alice", "gui", 200},
		{"admin api scim target delete", http.MethodDelete, "/admin/scim-targets/t-1", "/admin/scim-targets/:id", true, DefaultAppID, "admin-api", "api", 204},
		{"gui scim target test skipped", http.MethodPost, "/gui/scim/targets/t-1/test", "/gui/scim/targets/:id/test", false, "", "", "", 200},
		{"admin api scim target test skipped", http.MethodPost, "/admin/scim-targets/t-1/test", "/admin/scim-targets/:id/test", false, "", "", "", 200},
		{"step-up password route skipped", http.MethodPost, "/gui/step-up", "/gui/step-up", false, "", "", "", 200},
		{"step-up 2fa route skipped", http.MethodPost, "/gui/step-up/2fa", "/gui/step-up/2fa", false, "", "", "", 200},
		{"admin api ip rule", http.MethodPost, "/admin/apps/" + appID.String() + "/ip-rules", "/admin/apps/:id/ip-rules", true, appID.String(), "admin-api", "api", 200},
		{"admin api saml rotate", http.MethodPost, "/admin/apps/" + appID.String() + "/saml-idp/rotate-key", "/admin/apps/:id/saml-idp/rotate-key", true, appID.String(), "admin-api", "api", 200},
		{"admin api oidc import", http.MethodPost, "/admin/oidc/apps/" + appID.String() + "/clients/import", "/admin/oidc/apps/:id/clients/import", true, appID.String(), "admin-api", "api", 200},
		{"admin api email suppression", http.MethodPost, "/admin/email-suppressions", "/admin/email-suppressions", true, DefaultAppID, "admin-api", "api", 200},
		{"admin api org admin add", http.MethodPost, "/admin/organizations/" + orgID + "/admins", "/admin/organizations/:id/admins", true, DefaultAppID, "admin-api", "api", 200},
		{"admin api org sso branding", http.MethodPut, "/admin/organizations/" + orgID + "/sso-branding", "/admin/organizations/:id/sso-branding", true, DefaultAppID, "admin-api", "api", 200},
		{"admin api org sso branding delete", http.MethodDelete, "/admin/organizations/" + orgID + "/sso-branding", "/admin/organizations/:id/sso-branding", true, DefaultAppID, "admin-api", "api", 200},
		{"gui org sso branding", http.MethodPut, "/gui/sso/branding", "/gui/sso/branding", true, DefaultAppID, "alice", "gui", 200},
		{"gui org sso branding delete", http.MethodDelete, "/gui/sso/branding", "/gui/sso/branding", true, DefaultAppID, "alice", "gui", 200},
		{"admin api org admin role", http.MethodPut, "/admin/organizations/" + orgID + "/admins/a-1", "/admin/organizations/:id/admins/:admin_id", true, DefaultAppID, "admin-api", "api", 200},
		{"read is ignored", http.MethodGet, "/gui/applications/" + appID.String(), "/gui/applications/:id", false, "", "", "", 200},
		{"failed mutation is ignored", http.MethodPut, "/gui/applications/" + appID.String(), "/gui/applications/:id", false, "", "", "", 400},
		{"template preview skipped", http.MethodPost, "/gui/email-templates/preview", "/gui/email-templates/preview", false, "", "", "", 200},
		{"ip check skipped", http.MethodPost, "/gui/ip-rules/check", "/gui/ip-rules/check", false, "", "", "", 200},
		{"email test skipped", http.MethodPost, "/admin/email-servers/s-1/test", "/admin/email-servers/:id/test", false, "", "", "", 200},
		{"ai settings save audited", http.MethodPost, "/gui/ai", "/gui/ai", true, DefaultAppID, "alice", "gui", 200},
		{"ai operations save audited", http.MethodPost, "/gui/ai-operations", "/gui/ai-operations", true, DefaultAppID, "alice", "gui", 200},
		{"admin org ai settings save audited", http.MethodPut, "/admin/organizations/" + orgID + "/ai-settings", "/admin/organizations/:id/ai-settings", true, DefaultAppID, "admin-api", "api", 200},
		{"ai test connection skipped", http.MethodPost, "/gui/ai/test", "/gui/ai/test", false, "", "", "", 200},
		{"ai operations test skipped", http.MethodPost, "/gui/ai-operations/test", "/gui/ai-operations/test", false, "", "", "", 200},
		{"admin org ai test skipped", http.MethodPost, "/admin/organizations/" + orgID + "/ai-settings/test", "/admin/organizations/:id/ai-settings/test", false, "", "", "", 200},
		{"assistant conversation create skipped", http.MethodPost, "/gui/assistant/conversations", "/gui/assistant/conversations", false, "", "", "", 200},
		{"assistant message skipped", http.MethodPost, "/gui/assistant/conversations/c-1/messages", "/gui/assistant/conversations/:id/messages", false, "", "", "", 200},
		{"assistant cancel skipped", http.MethodPost, "/gui/assistant/conversations/c-1/cancel", "/gui/assistant/conversations/:id/cancel", false, "", "", "", 200},
		{"assistant conversation delete skipped", http.MethodDelete, "/gui/assistant/conversations/c-1", "/gui/assistant/conversations/:id", false, "", "", "", 200},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			entries := captureEntries(t)
			router := gin.New()

			methods := map[string]bool{http.MethodGet: true, http.MethodPost: true, http.MethodPut: true, http.MethodDelete: true}
			if !methods[testCase.method] {
				t.Fatalf("test uses an unsupported method %s", testCase.method)
			}

			// The GUI admin username is set by an earlier middleware; the API has none.
			setAdmin := func(c *gin.Context) {
				if testCase.wantVia == "gui" {
					c.Set(web.GUIAdminUsernameKey, "alice")
				}
				c.Next()
			}
			router.Use(setAdmin, AdminMutationMiddleware())
			router.Handle(testCase.method, testCase.route, func(c *gin.Context) {
				c.Status(testCase.status)
			})

			router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(testCase.method, testCase.path, nil))

			if !testCase.wantAudit {
				if len(*entries) != 0 {
					t.Fatalf("expected no audit entry, got %+v", *entries)
				}
				return
			}
			if len(*entries) != 1 {
				t.Fatalf("expected exactly one audit entry, got %d", len(*entries))
			}
			entry := (*entries)[0]
			if entry.eventType != EventAdminAction {
				t.Fatalf("event type: %q", entry.eventType)
			}
			if entry.appID.String() != testCase.wantAppID || entry.details["app_id"] != testCase.wantAppID {
				t.Fatalf("app id: entry=%s detail=%v, want %s", entry.appID, entry.details["app_id"], testCase.wantAppID)
			}
			if entry.details["admin"] != testCase.wantActor || entry.details["via"] != testCase.wantVia {
				t.Fatalf("actor/via: %v", entry.details)
			}
			if entry.details["action"] == "" || entry.details["target"] != testCase.path {
				t.Fatalf("action/target: %v", entry.details)
			}
			if entry.details["status"] != testCase.status {
				t.Fatalf("status detail: %v", entry.details["status"])
			}
		})
	}
}
