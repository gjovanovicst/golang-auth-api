package admin

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func (h *GUIHandler) renderAIOperations(c *gin.Context, status int, success, errMsg string) {
	if h.OrgAISettings == nil {
		web.PageError(c, http.StatusServiceUnavailable, "Organisation AI settings are not available.")
		return
	}
	organizationID, err := uuid.Parse(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError, "The active organization is not valid.")
		return
	}
	view, err := h.OrgAISettings.GetView(c.Request.Context(), organizationID)
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load organisation AI settings.")
		return
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, 0)
	usage := assistant.OrganizationUsageReport{
		OrganizationID: organizationID.String(), From: monthStart, To: monthEnd,
		Daily: []assistant.UsageDailyRow{}, Admins: []assistant.UsageAdminRow{}, Providers: []assistant.UsageProviderRow{},
	}
	usageBudget := assistant.OrganizationBudgetStatus{}
	usageError := ""
	if h.Assistant != nil {
		if report, usageErr := h.Assistant.OrganizationUsage(c.Request.Context(), organizationID, monthStart, monthEnd); usageErr != nil {
			usageError = "Failed to load organisation AI usage."
		} else {
			usage = report
		}
		if status, statusErr := h.Assistant.OrganizationBudgetStatus(c.Request.Context(), organizationID); statusErr != nil {
			usageError = "Failed to load organisation AI budget."
		} else {
			usageBudget = status
		}
	}
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "ai-operations",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"Settings":         view,
			"CanManage":        h.guiCanManageAdmins(c),
			"OrganizationName": activeOrganizationName(c),
			"Usage":            usage,
			"UsageTotal":       usage.Totals.InputTokens + usage.Totals.OutputTokens,
			"UsageBudget":      usageBudget,
			"UsageError":       usageError,
			"Success":          success,
			"Error":            errMsg,
		},
	}
	c.HTML(status, "ai_operations", data)
}

// AIOperationsPage renders the organisation AI operations page. Org owners/super-admins
// get the editable form; other admins get the safe read-only settings/status.
// GET /gui/ai-operations
func (h *GUIHandler) AIOperationsPage(c *gin.Context) {
	h.renderAIOperations(c, http.StatusOK, "", "")
}

// AIOperationsSave stores organisation AI settings. The API key field is write-only; an
// empty value keeps the stored key unless the clear checkbox is set.
// POST /gui/ai-operations
func (h *GUIHandler) AIOperationsSave(c *gin.Context) {
	if !h.guiCanManageAdmins(c) {
		web.PageError(c, http.StatusForbidden, "Only organization owners and super-admins can manage AI settings.")
		return
	}
	if h.OrgAISettings == nil {
		web.PageError(c, http.StatusServiceUnavailable, "Organisation AI settings are not available.")
		return
	}
	maxTokens, err := parseAIOperationsInt(c.PostForm("max_output_tokens"), ai.OrganizationAIDefaultMaxOutputTokens)
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "max_output_tokens must be an integer")
		return
	}
	temperature := ai.OrganizationAIDefaultTemperature
	if raw := strings.TrimSpace(c.PostForm("temperature")); raw != "" {
		parsed, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil {
			h.renderAIOperations(c, http.StatusBadRequest, "", "temperature must be a number")
			return
		}
		temperature = parsed
	}
	timeout, err := parseAIOperationsInt(c.PostForm("timeout_seconds"), ai.OrganizationAIDefaultTimeoutSeconds)
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "timeout_seconds must be an integer")
		return
	}
	dailyBudget, err := parseAIOperationsInt64(c.PostForm("daily_token_budget"))
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "daily_token_budget must be an integer")
		return
	}
	monthlyBudget, err := parseAIOperationsInt64(c.PostForm("monthly_token_budget"))
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "monthly_token_budget must be an integer")
		return
	}
	perAdminLimit, err := parseAIOperationsInt64(c.PostForm("per_admin_daily_token_limit"))
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "per_admin_daily_token_limit must be an integer")
		return
	}
	warning, err := parseAIOperationsInt(c.PostForm("warning_threshold_percent"), ai.OrganizationAIDefaultWarningPercent)
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", "warning_threshold_percent must be an integer")
		return
	}
	organizationID, err := uuid.Parse(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError, "The active organization is not valid.")
		return
	}
	enabled := c.PostForm("enabled") == "1" || strings.EqualFold(c.PostForm("enabled"), "true") || c.PostForm("enabled") == "on"
	_, err = h.OrgAISettings.Save(c.Request.Context(), organizationID, ai.OrganizationSettingsInput{
		Enabled:                 enabled,
		Mode:                    c.PostForm("mode"),
		Provider:                c.PostForm("provider"),
		BaseURL:                 c.PostForm("base_url"),
		Model:                   c.PostForm("model"),
		APIVersion:              c.PostForm("api_version"),
		APIKey:                  c.PostForm("api_key"),
		ClearAPIKey:             c.PostForm("clear_api_key") == "1" || c.PostForm("clear_api_key") == "on",
		MaxOutputTokens:         maxTokens,
		Temperature:             temperature,
		TimeoutSeconds:          timeout,
		DailyTokenBudget:        dailyBudget,
		MonthlyTokenBudget:      monthlyBudget,
		PerAdminDailyTokenLimit: perAdminLimit,
		WarningThresholdPercent: warning,
	}, getAdminUsername(c))
	if err != nil {
		h.renderAIOperations(c, http.StatusBadRequest, "", err.Error())
		return
	}
	h.renderAIOperations(c, http.StatusOK, "Organisation AI settings saved.", "")
}

// AIOperationsTest tests the organisation's effective provider and renders a key-free result.
// POST /gui/ai-operations/test
func (h *GUIHandler) AIOperationsTest(c *gin.Context) {
	if !h.guiCanManageAdmins(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only organization owners and super-admins can test AI settings.</div>`)
		return
	}
	if h.OrgAISettings == nil {
		c.HTML(http.StatusServiceUnavailable, "ai_test_result", gin.H{"Error": "Organisation AI settings are not available."})
		return
	}
	organizationID, err := uuid.Parse(guiActiveOrganizationID(c))
	if err != nil {
		c.HTML(http.StatusInternalServerError, "ai_test_result", gin.H{"Error": "The active organization is not valid."})
		return
	}
	result, err := h.OrgAISettings.TestConnection(c.Request.Context(), organizationID)
	if err != nil {
		c.HTML(http.StatusBadRequest, "ai_test_result", gin.H{"Error": err.Error()})
		return
	}
	c.HTML(http.StatusOK, "ai_test_result", gin.H{
		"Success":   true,
		"Model":     result.Model,
		"LatencyMs": result.Latency.Milliseconds(),
		"Warning":   result.Warning,
	})
}

func parseAIOperationsInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}

func parseAIOperationsInt64(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	return strconv.ParseInt(raw, 10, 64)
}
