package admin

import (
	"errors"
	"net/http"
	"strings"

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
