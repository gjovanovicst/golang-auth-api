package admin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type memoryOrgAIStore struct {
	rows map[uuid.UUID]*models.OrganizationAISettings
}

func (s *memoryOrgAIStore) Load(_ context.Context, organizationID uuid.UUID) (*models.OrganizationAISettings, error) {
	if row := s.rows[organizationID]; row != nil {
		copyRow := *row
		return &copyRow, nil
	}
	return nil, nil
}

func (s *memoryOrgAIStore) Save(_ context.Context, row *models.OrganizationAISettings) error {
	copyRow := *row
	s.rows[row.OrganizationID] = &copyRow
	return nil
}

func testOrgAICipher(t *testing.T) *webhook.Cipher {
	t.Helper()
	cipher, err := webhook.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func organizationAIRouter(handler *Handler, orgID uuid.UUID, otherOrgID uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.AdminSuperAdminKey, false)
		c.Set(web.ApiKeyOrganizationIDKey, orgID)
		c.Set(web.ActiveOrganizationIDKey, orgID)
		c.Set(web.ActiveOrganizationNameKey, "Acme")
		_ = otherOrgID
		c.Next()
	})
	router.GET("/admin/organizations/:id/ai-settings", handler.GetOrganizationAISettings)
	router.PUT("/admin/organizations/:id/ai-settings", handler.SetOrganizationAISettings)
	router.POST("/admin/organizations/:id/ai-settings/test", handler.TestOrganizationAISettings)
	router.GET("/admin/organizations/:id/ai-usage", handler.GetOrganizationAIUsage)
	return router
}

func orgAIRequest(t *testing.T, router *gin.Engine, method, path, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != want {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, recorder.Code, want, recorder.Body.String())
	}
	return recorder
}

func TestOrganizationAISettingsAPIOwnerScopeAndSecrets(t *testing.T) {
	store := &memoryOrgAIStore{rows: map[uuid.UUID]*models.OrganizationAISettings{}}
	service := ai.NewOrganizationSettingsService(store, testOrgAICipher(t), nil)
	orgID := uuid.New()
	otherOrgID := uuid.New()
	handler := &Handler{OrgAISettings: service}
	router := organizationAIRouter(handler, orgID, otherOrgID)

	defaults := orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+orgID.String()+"/ai-settings", "", http.StatusOK)
	var view dto.OrganizationAISettingsResponse
	if err := json.Unmarshal(defaults.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Stored || !view.Enabled || view.Mode != models.OrganizationAIModeDefault || view.APIKeyStored {
		t.Fatalf("unexpected defaults: %+v", view)
	}
	// An organisation-bound key cannot address another organisation.
	orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+otherOrgID.String()+"/ai-settings", "", http.StatusNotFound)
	orgAIRequest(t, router, http.MethodPut, "/admin/organizations/"+otherOrgID.String()+"/ai-settings", `{}`, http.StatusNotFound)

	secret := "org-api-secret-key"
	body := `{"mode":"byo","provider":"anthropic","model":"claude-test","api_key":"` + secret + `","max_output_tokens":512,"temperature":0.1,"timeout_seconds":30,"daily_token_budget":1000}`
	saved := orgAIRequest(t, router, http.MethodPut, "/admin/organizations/"+orgID.String()+"/ai-settings", body, http.StatusOK)
	if strings.Contains(saved.Body.String(), secret) {
		t.Fatal("API response leaked the provider key")
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if !view.Stored || !view.Enabled || view.Mode != models.OrganizationAIModeBYO || !view.APIKeyStored || view.DailyTokenBudget != 1000 {
		t.Fatalf("unexpected saved view: %+v", view)
	}
	previousCiphertext := store.rows[orgID].APIKeyEnc
	// Omitted enabled preserves the stored state; empty key preserves ciphertext.
	orgAIRequest(t, router, http.MethodPut, "/admin/organizations/"+orgID.String()+"/ai-settings", `{"mode":"byo","provider":"anthropic","model":"claude-test","max_output_tokens":512,"temperature":0.1,"timeout_seconds":30}`, http.StatusOK)
	if store.rows[orgID].APIKeyEnc != previousCiphertext || !store.rows[orgID].Enabled {
		t.Fatal("empty key or omitted enabled changed stored state")
	}
	orgAIRequest(t, router, http.MethodPut, "/admin/organizations/"+orgID.String()+"/ai-settings", `{"enabled":false,"mode":"bad"}`, http.StatusBadRequest)
	store.rows[orgID].Enabled = false
	orgAIRequest(t, router, http.MethodPost, "/admin/organizations/"+orgID.String()+"/ai-settings/test", "", http.StatusBadRequest)
}

// adminUsageStore embeds assistant.Store only to satisfy the service field type; these tests
// call only the report/budget methods it implements explicitly.
type adminUsageStore struct {
	assistant.Store
	report   assistant.OrganizationUsageReport
	org      assistant.UsageSummary
	adminSum assistant.UsageSummary
}

func (s *adminUsageStore) OrganizationUsage(context.Context, uuid.UUID, time.Time, time.Time) (assistant.OrganizationUsageReport, error) {
	return s.report, nil
}

func (s *adminUsageStore) OrganizationUsageSince(context.Context, uuid.UUID, time.Time) (assistant.UsageSummary, error) {
	return s.org, nil
}

func (s *adminUsageStore) UsageSince(context.Context, uuid.UUID, uuid.UUID, time.Time) (assistant.UsageSummary, error) {
	return s.adminSum, nil
}

func TestOrganizationAIUsageAPIScopeAndReport(t *testing.T) {
	store := &memoryOrgAIStore{rows: map[uuid.UUID]*models.OrganizationAISettings{}}
	orgID := uuid.New()
	otherOrgID := uuid.New()
	store.rows[orgID] = &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeDefault,
		DailyTokenBudget: 100, MonthlyTokenBudget: 500, PerAdminDailyTokenLimit: 200, WarningThresholdPercent: 80,
	}
	orgSettings := ai.NewOrganizationSettingsService(store, testOrgAICipher(t), nil)
	orgSettings.Env = func(string) string { return "" }
	usageStore := &adminUsageStore{
		report: assistant.OrganizationUsageReport{
			Totals:    assistant.UsageSummary{InputTokens: 40, OutputTokens: 20, EstimatedTokens: 5, Messages: 2},
			Daily:     []assistant.UsageDailyRow{{Day: "2026-12-29", InputTokens: 40, OutputTokens: 20, EstimatedTokens: 5, Messages: 2}},
			Admins:    []assistant.UsageAdminRow{{AdminID: uuid.New(), AdminUsername: "owner", InputTokens: 40, OutputTokens: 20, Messages: 2}},
			Providers: []assistant.UsageProviderRow{{Provider: "openai-compatible", Model: "org-model", InputTokens: 40, OutputTokens: 20, Messages: 2}},
		},
		org:      assistant.UsageSummary{InputTokens: 90},
		adminSum: assistant.UsageSummary{InputTokens: 20},
	}
	assistantService := assistant.NewService(usageStore, nil, nil)
	assistantService.OrgSettings = orgSettings
	handler := &Handler{OrgAISettings: orgSettings, Assistant: assistantService}
	router := organizationAIRouter(handler, orgID, otherOrgID)

	response := orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+orgID.String()+"/ai-usage?from=2026-12-01&to=2026-12-29", "", http.StatusOK)
	var report dto.OrganizationAIUsageResponse
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.OrganizationID != orgID.String() || report.From != "2026-12-01" || report.To != "2026-12-29" ||
		report.Totals.TotalTokens != 60 || report.Totals.EstimatedTokens != 5 || len(report.Daily) != 1 ||
		len(report.Admins) != 1 || len(report.Providers) != 1 {
		t.Fatalf("unexpected usage response: %+v", report)
	}
	if report.Budget.DailyTokens != 90 || report.Budget.DailyLimit != 100 || report.Budget.PerAdminDailyLimit != 200 || report.Budget.Warning == "" {
		t.Fatalf("unexpected budget status: %+v", report.Budget)
	}
	orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+otherOrgID.String()+"/ai-usage", "", http.StatusNotFound)
	orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+orgID.String()+"/ai-usage?from=bad", "", http.StatusBadRequest)
	orgAIRequest(t, router, http.MethodGet, "/admin/organizations/"+orgID.String()+"/ai-usage?from=2026-12-29&to=2026-12-01", "", http.StatusBadRequest)
}
