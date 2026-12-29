package admin

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func (h *Handler) organizationForAISettings(c *gin.Context) (*models.Organization, bool) {
	if h.OrgAISettings == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "Organisation AI settings are not available"})
		return nil, false
	}
	organizationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid organization ID"})
		return nil, false
	}
	if active := activeOrganizationID(c); active != uuid.Nil {
		if active != organizationID {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
			return nil, false
		}
		organization := &models.Organization{ID: organizationID, Name: activeOrganizationName(c)}
		c.Set(web.ActiveOrganizationIDKey, organization.ID)
		c.Set(web.ActiveOrganizationNameKey, organization.Name)
		return organization, true
	}
	if h.Repo == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return nil, false
	}
	organization, err := h.Repo.GetOrganizationByID(organizationID.String())
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return nil, false
	}
	c.Set(web.ActiveOrganizationIDKey, organization.ID)
	c.Set(web.ActiveOrganizationNameKey, organization.Name)
	return organization, true
}

func organizationAISettingsResponse(view ai.OrganizationSettingsView) dto.OrganizationAISettingsResponse {
	return dto.OrganizationAISettingsResponse{
		OrganizationID:          view.OrganizationID.String(),
		Stored:                  view.Stored,
		Enabled:                 view.Enabled,
		Mode:                    view.Mode,
		Provider:                view.Provider,
		BaseURL:                 view.BaseURL,
		Model:                   view.Model,
		APIVersion:              view.APIVersion,
		APIKeyStored:            view.HasAPIKey,
		MaxOutputTokens:         view.MaxOutputTokens,
		Temperature:             view.Temperature,
		TimeoutSeconds:          view.TimeoutSeconds,
		DailyTokenBudget:        view.DailyTokenBudget,
		MonthlyTokenBudget:      view.MonthlyTokenBudget,
		PerAdminDailyTokenLimit: view.PerAdminDailyTokenLimit,
		WarningThresholdPercent: view.WarningThresholdPercent,
		UpdatedBy:               view.UpdatedBy,
		UpdatedAt:               view.UpdatedAt,
	}
}

func writeOrganizationAIError(c *gin.Context, err error, fallback string) {
	var inputErr *ai.OrganizationSettingsInputError
	if errors.As(err, &inputErr) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: inputErr.Message})
		return
	}
	if strings.Contains(err.Error(), "encryption is not configured") {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: fallback})
}

// GetOrganizationAISettings returns the safe organisation AI configuration.
// @Summary Get organisation AI settings
// @Description Returns safe organisation AI settings (never keys) and defaults when no row exists. Requires super-admin/global access or an organisation-bound admin key for this organisation (scope organizations:read).
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {object} dto.OrganizationAISettingsResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/ai-settings [get]
func (h *Handler) GetOrganizationAISettings(c *gin.Context) {
	organization, ok := h.organizationForAISettings(c)
	if !ok {
		return
	}
	view, err := h.OrgAISettings.GetView(c.Request.Context(), organization.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organisation AI settings"})
		return
	}
	c.JSON(http.StatusOK, organizationAISettingsResponse(view))
}

// SetOrganizationAISettings upserts organisation AI settings. The API key is write-only;
// an empty key preserves the stored ciphertext unless clear_api_key is true.
// @Summary Set organisation AI settings
// @Description Upsert organisation-scoped AI settings, budgets and BYO provider configuration. API keys are write-only encrypted values and never returned. Requires super-admin/global access or an organisation-bound admin key for this organisation (scope organizations:write).
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param settings body dto.SetOrganizationAISettingsRequest true "Organisation AI settings"
// @Success 200 {object} dto.OrganizationAISettingsResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/ai-settings [put]
func (h *Handler) SetOrganizationAISettings(c *gin.Context) {
	organization, ok := h.organizationForAISettings(c)
	if !ok {
		return
	}
	var req dto.SetOrganizationAISettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	current, err := h.OrgAISettings.GetView(c.Request.Context(), organization.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organisation AI settings"})
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if current.Stored {
		enabled = current.Enabled
	}
	view, err := h.OrgAISettings.Save(c.Request.Context(), organization.ID, ai.OrganizationSettingsInput{
		Enabled:                 enabled,
		Mode:                    req.Mode,
		Provider:                req.Provider,
		BaseURL:                 req.BaseURL,
		Model:                   req.Model,
		APIVersion:              req.APIVersion,
		APIKey:                  req.APIKey,
		ClearAPIKey:             req.ClearAPIKey,
		MaxOutputTokens:         req.MaxOutputTokens,
		Temperature:             req.Temperature,
		TimeoutSeconds:          req.TimeoutSeconds,
		DailyTokenBudget:        req.DailyTokenBudget,
		MonthlyTokenBudget:      req.MonthlyTokenBudget,
		PerAdminDailyTokenLimit: req.PerAdminDailyTokenLimit,
		WarningThresholdPercent: req.WarningThresholdPercent,
	}, "admin-api")
	if err != nil {
		writeOrganizationAIError(c, err, "Failed to save organisation AI settings")
		return
	}
	c.JSON(http.StatusOK, organizationAISettingsResponse(view))
}

// TestOrganizationAISettings tests the organisation's effective provider without
// exchanging tokens or returning secrets.
// @Summary Test organisation AI provider
// @Description Test the organisation's BYO provider when mode=byo, otherwise the deployment default. Never returns provider keys.
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {object} dto.AIProviderTestResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/ai-settings/test [post]
func (h *Handler) TestOrganizationAISettings(c *gin.Context) {
	organization, ok := h.organizationForAISettings(c)
	if !ok {
		return
	}
	result, err := h.OrgAISettings.TestConnection(c.Request.Context(), organization.ID)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, dto.AIProviderTestResponse{
		Success:   true,
		Model:     result.Model,
		LatencyMs: result.Latency.Milliseconds(),
		Warning:   result.Warning,
	})
}

func aiUsageTotals(input, output, estimated, messages int64) dto.AIUsageTotals {
	return dto.AIUsageTotals{
		InputTokens: input, OutputTokens: output, EstimatedTokens: estimated,
		TotalTokens: input + output, Messages: messages,
	}
}

func parseAIUsageDate(raw string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", strings.TrimSpace(raw), time.UTC)
}

// GetOrganizationAIUsage returns a bounded, content-free organisation AI usage report.
// @Summary Get organisation AI usage
// @Description Returns token totals by UTC day, admin and provider/model plus current budget status. Dates are inclusive UTC days (default current month to today; max 366 days). No message content or secrets are returned. Requires super-admin/global access or an organisation-bound admin key for this organisation (scope organizations:read).
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param from query string false "Inclusive UTC start date (YYYY-MM-DD)"
// @Param to query string false "Inclusive UTC end date (YYYY-MM-DD)"
// @Success 200 {object} dto.OrganizationAIUsageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/ai-usage [get]
func (h *Handler) GetOrganizationAIUsage(c *gin.Context) {
	organization, ok := h.organizationForAISettings(c)
	if !ok {
		return
	}
	if h.Assistant == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "AI assistant usage is not available"})
		return
	}
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		parsed, err := parseAIUsageDate(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "from must use YYYY-MM-DD"})
			return
		}
		from = parsed
	}
	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		parsed, err := parseAIUsageDate(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "to must use YYYY-MM-DD"})
			return
		}
		to = parsed
	}
	if to.Before(from) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "to must not be before from"})
		return
	}
	toExclusive := to.AddDate(0, 0, 1)
	if toExclusive.Sub(from) > 366*24*time.Hour {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "usage range must not exceed 366 days"})
		return
	}
	report, err := h.Assistant.OrganizationUsage(c.Request.Context(), organization.ID, from, toExclusive)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organisation AI usage"})
		return
	}
	budget, err := h.Assistant.OrganizationBudgetStatus(c.Request.Context(), organization.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organisation AI budget"})
		return
	}
	response := dto.OrganizationAIUsageResponse{
		OrganizationID: organization.ID.String(),
		From:           from.Format("2006-01-02"),
		To:             to.Format("2006-01-02"),
		Totals:         aiUsageTotals(report.Totals.InputTokens, report.Totals.OutputTokens, report.Totals.EstimatedTokens, report.Totals.Messages),
		Daily:          make([]dto.AIUsageDaily, 0, len(report.Daily)),
		Admins:         make([]dto.AIUsageAdmin, 0, len(report.Admins)),
		Providers:      make([]dto.AIUsageProvider, 0, len(report.Providers)),
		Budget: dto.AIUsageBudgetStatus{
			DailyTokens: budget.DailyTokens, DailyLimit: budget.DailyLimit,
			MonthlyTokens: budget.MonthlyTokens, MonthlyLimit: budget.MonthlyLimit,
			PerAdminDailyLimit: budget.PerAdminDailyLimit, WarningThresholdPercent: budget.WarningThresholdPercent,
			Warning: budget.Warning,
		},
	}
	for _, row := range report.Daily {
		response.Daily = append(response.Daily, dto.AIUsageDaily{
			Day: row.Day, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
			EstimatedTokens: row.EstimatedTokens, TotalTokens: row.InputTokens + row.OutputTokens, Messages: row.Messages,
		})
	}
	for _, row := range report.Admins {
		response.Admins = append(response.Admins, dto.AIUsageAdmin{
			AdminID: row.AdminID.String(), AdminUsername: row.AdminUsername,
			InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
			EstimatedTokens: row.EstimatedTokens, TotalTokens: row.InputTokens + row.OutputTokens, Messages: row.Messages,
		})
	}
	for _, row := range report.Providers {
		response.Providers = append(response.Providers, dto.AIUsageProvider{
			Provider: row.Provider, Model: row.Model,
			InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
			EstimatedTokens: row.EstimatedTokens, TotalTokens: row.InputTokens + row.OutputTokens, Messages: row.Messages,
		})
	}
	c.JSON(http.StatusOK, response)
}
