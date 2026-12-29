package aitools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/admin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

func TestRegistryDefinitionsAreStableAndValid(t *testing.T) {
	r := NewRegistry(nil)
	defs := r.Definitions()
	if len(defs) < 19 {
		t.Fatalf("expected at least 19 tools, got %d", len(defs))
	}
	want := map[string]bool{
		"search_docs": true, "get_api_operation": true, "list_tenants": true,
		"list_applications": true, "get_application": true, "search_users": true,
		"get_user": true, "list_ip_rules": true, "list_roles": true,
		"list_permissions": true, "list_api_keys": true, "list_oidc_clients": true,
		"list_email_servers": true, "list_email_suppressions": true,
		"list_webhook_endpoints": true, "list_webhook_deliveries": true,
		"list_activity_logs": true, "get_effective_settings": true,
		"get_session_summary": true, "get_sso_status": true,
		"get_scim_status": true, "get_ai_status": true,
	}
	seen := map[string]bool{}
	for _, def := range defs {
		if seen[def.Name] {
			t.Fatalf("duplicate tool %q", def.Name)
		}
		seen[def.Name] = true
		if def.Description == "" {
			t.Fatalf("tool %q has no description", def.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(def.Parameters, &schema); err != nil {
			t.Fatalf("tool %q has invalid JSON schema: %v", def.Name, err)
		}
		if schema["type"] != "object" {
			t.Fatalf("tool %q schema is not an object", def.Name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("missing tool %q", name)
		}
	}
}

func TestDocsSearchAndAPIOperation(t *testing.T) {
	r := NewRegistry(nil)
	org := uuid.New()
	out, err := r.Execute(context.Background(), ai.ToolCall{
		Name: "search_docs", Arguments: json.RawMessage(`{"query":"SCIM","limit":5}`),
	}, org, uuid.New())
	if err != nil {
		t.Fatalf("search_docs: %v", err)
	}
	if !strings.HasPrefix(out, "<tool_data>") || !strings.Contains(out, "26-scim.md") {
		t.Fatalf("search_docs did not return the SCIM guide: %s", out)
	}

	out, err = r.Execute(context.Background(), ai.ToolCall{
		Name: "get_api_operation", Arguments: json.RawMessage(`{"method":"GET","path":"/admin/tenants"}`),
	}, org, uuid.New())
	if err != nil {
		t.Fatalf("get_api_operation: %v", err)
	}
	if !strings.Contains(out, "operation_id") || !strings.Contains(out, "/admin/tenants") {
		t.Fatalf("get_api_operation missing operation fields: %s", out)
	}
	if _, err := r.Execute(context.Background(), ai.ToolCall{
		Name: "get_api_operation", Arguments: json.RawMessage(`{"method":"TRACE","path":"/admin/tenants"}`),
	}, org, uuid.New()); err == nil {
		t.Fatal("expected unsupported method error")
	}
}

func TestRegistryRejectsUnknownAndInvalidCalls(t *testing.T) {
	r := NewRegistry(nil)
	org := uuid.New()
	if _, err := r.Execute(context.Background(), ai.ToolCall{Name: "no_such_tool", Arguments: json.RawMessage(`{}`)}, org, uuid.New()); err == nil {
		t.Fatal("expected unknown tool error")
	}
	if _, err := r.Execute(context.Background(), ai.ToolCall{Name: "search_docs", Arguments: json.RawMessage(`{"query":"x","bogus":1}`)}, org, uuid.New()); err == nil {
		t.Fatal("expected unknown-argument error")
	}
	if _, err := r.Execute(context.Background(), ai.ToolCall{Name: "search_docs", Arguments: json.RawMessage(`{"query":"x"}`)}, uuid.Nil, uuid.New()); err == nil {
		t.Fatal("expected active-organization error")
	}
	if _, err := r.Execute(context.Background(), ai.ToolCall{Name: "list_tenants", Arguments: json.RawMessage(`{}`)}, org, uuid.New()); err == nil {
		t.Fatal("expected unavailable reader error")
	}
}

func TestToolResultAndRowCaps(t *testing.T) {
	if n := FormatLimit(0); n != 20 {
		t.Fatalf("default limit = %d", n)
	}
	if n := FormatLimit(500); n != 50 {
		t.Fatalf("max limit = %d", n)
	}
	if _, err := encodeToolResult(strings.Repeat("x", maxToolResultBytes+1)); err == nil {
		t.Fatal("expected oversized tool result error")
	}
	out, err := encodeToolResult(map[string]string{"ok": "yes"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "<tool_data>") || !strings.HasSuffix(out, "</tool_data>") {
		t.Fatalf("tool data not delimited: %s", out)
	}
}

func TestSafeDTOsOmitSecrets(t *testing.T) {
	const secret = "TOP-SECRET-SENTINEL"
	now := time.Now()
	secretPtr := secret
	user := models.User{
		ID: uuid.New(), OrganizationID: uuid.New(), Email: "u@example.com", Name: "User",
		PasswordHash: secret, TwoFASecret: secret, TwoFARecoveryCodes: datatypes.JSON(`["` + secret + `"]`),
		BackupEmail: secret, TwoFAPreviousSecret: secret, PhoneNumber: secret, LockReason: secret,
		CreatedAt: now, UpdatedAt: now,
	}
	app := models.Application{
		ID: uuid.New(), TenantID: uuid.New(), Name: "App", Description: "d",
		BfCaptchaSecretKey: &secretPtr, EmailIngestSendGridKey: secret,
		EmailIngestPostmarkTokenHash: secret, EmailIngestSESTopicARN: secret,
		EmailDSNUsername: secret, EmailDSNPasswordEnc: []byte(secret), OIDCRSAPrivateKey: secret,
		CreatedAt: now, UpdatedAt: now,
	}
	apiKey := models.ApiKey{ID: uuid.New(), KeyType: "admin", Name: "key", KeyHash: secret, KeyPrefix: "p", KeySuffix: "s", CreatedAt: now, UpdatedAt: now}
	oidc := models.OIDCClient{ID: uuid.New(), AppID: uuid.New(), Name: "client", ClientID: "cid", ClientSecretHash: secret, CreatedAt: now, UpdatedAt: now}
	emailServer := models.EmailServerConfig{ID: uuid.New(), Name: "mail", SMTPHost: "smtp.example.com", SMTPUsername: secret, SMTPPassword: secret, SenderCheckReport: json.RawMessage(`{"` + secret + `":true}`), CreatedAt: now}
	suppression := models.EmailSuppression{ID: uuid.New(), AppID: uuid.New(), Email: "s@example.com", Note: secret, CreatedAt: now}
	endpoint := models.WebhookEndpoint{ID: uuid.New(), AppID: uuid.New(), EventType: "user.registered", URL: "https://example.com/hook", Secret: secret, SecretEnc: []byte(secret), CreatedAt: now}
	delivery := models.WebhookDelivery{ID: uuid.New(), EndpointID: endpoint.ID, AppID: endpoint.AppID, EventType: "user.registered", Payload: secret, ResponseBody: secret, ErrorMessage: "safe", CreatedAt: now}
	log := models.ActivityLog{ID: uuid.New(), AppID: endpoint.AppID, UserID: uuid.New(), EventType: "USER_LOGIN", Severity: "IMPORTANT", Timestamp: now, Details: json.RawMessage(`{"secret":"` + secret + `"}`), UserAgent: secret, IPAddress: "203.0.113.10"}

	shapes := map[string]any{
		"tenants":            safeTenants([]models.Tenant{{ID: uuid.New(), Name: "t", CreatedAt: now}}),
		"application":        safeApplications([]models.Application{app}),
		"users":              safeUsers([]models.User{user}),
		"ip_rules":           safeIPRules([]models.IPRule{{ID: uuid.New(), AppID: uuid.New(), Value: "203.0.113.0/24"}}),
		"roles":              safeRoles([]models.Role{{ID: uuid.New(), AppID: uuid.New(), Name: "admin", Permissions: []models.Permission{{Resource: "users", Action: "read"}}}}),
		"permissions":        safePermissions([]models.Permission{{Resource: "users", Action: "read"}}),
		"api_keys":           safeAPIKeys([]models.ApiKey{apiKey}),
		"oidc_clients":       safeOIDCClients([]models.OIDCClient{oidc}),
		"email_servers":      safeEmailServers([]models.EmailServerConfig{emailServer}),
		"email_suppressions": safeSuppressions([]models.EmailSuppression{suppression}),
		"webhook_endpoints":  safeWebhookEndpoints([]models.WebhookEndpoint{endpoint}),
		"deliveries":         safeWebhookDeliveries([]models.WebhookDelivery{delivery}),
		"activity_logs":      safeActivityLogs([]models.ActivityLog{log}),
		"settings":           safeSettings([]admin.SettingsCategory{{Slug: "general", Settings: []admin.ResolvedSetting{{Definition: admin.SettingDefinition{Key: "APP_NAME", Label: "Name"}, Value: "Auth API"}, {Definition: admin.SettingDefinition{Key: "JWT_SECRET", Sensitive: true, Label: "JWT secret"}, Value: secret}}}}),
		"session_summary":    []SessionSummaryRecord{{AppID: uuid.NewString(), AppName: "App", Sessions: 2}},
	}
	for name, shape := range shapes {
		raw, err := json.Marshal(shape)
		if err != nil {
			t.Fatalf("%s marshal: %v", name, err)
		}
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s leaked a secret field: %s", name, raw)
		}
	}
	raw, _ := json.Marshal(shapes["settings"])
	if !strings.Contains(string(raw), "APP_NAME") || strings.Contains(string(raw), "JWT_SECRET") {
		t.Errorf("settings allowlist/filter failed: %s", raw)
	}
	if strings.Contains(string(shapes["deliveries"].([]webhookDeliveryDTO)[0].ErrorMessage), secret) {
		t.Error("delivery error message unexpectedly changed")
	}
}
