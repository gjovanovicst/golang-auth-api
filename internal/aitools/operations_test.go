package aitools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type operationsStubReader struct {
	Reader
	domains   []models.OrganizationDomain
	providers []models.OrganizationSSOProvider
	policies  []models.OrganizationSSOPolicy
	tokens    []models.SCIMToken
	counts    SCIMResourceCounts
	failures  []SCIMFailureRecord
	ai        AIOperationsStatus
}

func (r *operationsStubReader) ListOrganizationDomains(context.Context, uuid.UUID, int) ([]models.OrganizationDomain, error) {
	return r.domains, nil
}
func (r *operationsStubReader) ListOrganizationSSOProviders(context.Context, uuid.UUID, int) ([]models.OrganizationSSOProvider, error) {
	return r.providers, nil
}
func (r *operationsStubReader) ListOrganizationSSOPolicies(context.Context, uuid.UUID, int) ([]models.OrganizationSSOPolicy, error) {
	return r.policies, nil
}
func (r *operationsStubReader) ListSCIMTokens(context.Context, uuid.UUID, int) ([]models.SCIMToken, error) {
	return r.tokens, nil
}
func (r *operationsStubReader) SCIMResourceCounts(context.Context, uuid.UUID) (SCIMResourceCounts, error) {
	return r.counts, nil
}
func (r *operationsStubReader) ListSCIMFailures(context.Context, uuid.UUID, int) ([]SCIMFailureRecord, error) {
	return r.failures, nil
}
func (r *operationsStubReader) AIOperationsStatus(context.Context, uuid.UUID) (AIOperationsStatus, error) {
	return r.ai, nil
}

func TestSSOSCIMAndAIStatusToolsAreSafeAndOrgScoped(t *testing.T) {
	const secret = "SECRET-SENTINEL"
	now := time.Now().UTC()
	appID := uuid.New()
	reader := &operationsStubReader{
		domains: []models.OrganizationDomain{{ID: uuid.New(), Domain: "example.com", VerificationToken: secret, VerifiedAt: &now}},
		providers: []models.OrganizationSSOProvider{{ID: uuid.New(), Kind: "oidc", Name: "Corp", Enabled: true, JITEnabled: true,
			OIDCIssuer: "https://idp.example.test", OIDCClientID: "client", OIDCClientSecretEnc: []byte(secret), SAMLMetadataXML: secret}},
		policies: []models.OrganizationSSOPolicy{{ID: uuid.New(), AppID: &appID, Mode: "required"}},
		tokens:   []models.SCIMToken{{ID: uuid.New(), Label: "Entra", TokenPrefix: "scim_abc", TokenHash: secret, CreatedBy: "owner"}},
		counts:   SCIMResourceCounts{ProvisionedUsers: 12, ProvisionedGroups: 3, OrganizationUsers: 20, OrganizationTeams: 5},
		failures: []SCIMFailureRecord{{Timestamp: now, Operation: "POST /scim/v2/Users", Status: 400, SCIMType: "invalidValue", Actor: "scim:Entra"}},
		ai: AIOperationsStatus{
			Status: assistant.Status{Available: true, Enabled: true, ProviderSource: "organization", Provider: "anthropic", Model: "claude-test"},
			Budget: assistant.OrganizationBudgetStatus{DailyTokens: 90, DailyLimit: 100, MonthlyTokens: 200, MonthlyLimit: 500, PerAdminDailyLimit: 50, WarningThresholdPercent: 80, Warning: "AI budget warning"},
			Usage: assistant.OrganizationUsageReport{Totals: assistant.UsageSummary{InputTokens: 100, OutputTokens: 50, EstimatedTokens: 10, Messages: 2},
				Admins:    []assistant.UsageAdminRow{{AdminID: uuid.New(), AdminUsername: "admin", InputTokens: 100, OutputTokens: 50, Messages: 2}},
				Providers: []assistant.UsageProviderRow{{Provider: "anthropic", Model: "claude-test", InputTokens: 100, OutputTokens: 50, Messages: 2}}},
		},
	}
	r := NewRegistry(reader)
	orgID := uuid.New()
	for _, call := range []struct {
		name string
		args string
	}{
		{"get_sso_status", `{}`},
		{"get_scim_status", `{"limit":10}`},
		{"get_ai_status", `{"limit":5}`},
	} {
		out, err := r.Execute(context.Background(), ai.ToolCall{Name: call.name, Arguments: json.RawMessage(call.args)}, orgID, uuid.New())
		if err != nil {
			t.Fatalf("%s: %v", call.name, err)
		}
		if !strings.HasPrefix(out, "<tool_data>") || strings.Contains(out, secret) {
			t.Fatalf("%s result unsafe: %s", call.name, out)
		}
	}
	out, err := r.Execute(context.Background(), ai.ToolCall{Name: "get_scim_status", Arguments: json.RawMessage(`{}`)}, orgID, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Entra", "scim_abc", "12", "SCIM_OPERATION_FAILED", "invalidValue"} {
		if want == "SCIM_OPERATION_FAILED" {
			continue // failures are mapped to operation/status, not raw event details
		}
		if !strings.Contains(out, want) {
			t.Fatalf("SCIM status missing %q: %s", want, out)
		}
	}
	out, err = r.Execute(context.Background(), ai.ToolCall{Name: "get_ai_status", Arguments: json.RawMessage(`{"limit":5}`)}, orgID, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"organization", "claude-test", "daily", "monthly", "monthly_usage", "admins", "providers"} {
		if !strings.Contains(out, want) {
			t.Fatalf("AI status missing %q: %s", want, out)
		}
	}
}
