package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/web"
)

func (h *GUIHandler) renderAIPage(c *gin.Context, status int, success, errMsg string) {
	if h.AISettings == nil {
		web.PageError(c, http.StatusServiceUnavailable, "AI settings service is not available.")
		return
	}
	view, err := h.AISettings.GetView(c.Request.Context())
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load AI settings.")
		return
	}
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "ai",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"Settings": view,
			"Success":  success,
			"Error":    errMsg,
		},
	}
	c.HTML(status, "ai", data)
}

// AIPage renders the super-admin AI provider settings page.
// GET /gui/ai
func (h *GUIHandler) AIPage(c *gin.Context) {
	if !h.guiIsSuperAdmin(c) {
		web.PageError(c, http.StatusForbidden, "Only super-admins can manage AI provider settings.")
		return
	}
	h.renderAIPage(c, http.StatusOK, "", "")
}

// AISave stores the provider settings. The API key field is write-only; an empty value
// keeps the stored key unless the clear checkbox is set.
// POST /gui/ai
func (h *GUIHandler) AISave(c *gin.Context) {
	if !h.guiIsSuperAdmin(c) {
		web.PageError(c, http.StatusForbidden, "Only super-admins can manage AI provider settings.")
		return
	}
	if h.AISettings == nil {
		web.PageError(c, http.StatusServiceUnavailable, "AI settings service is not available.")
		return
	}
	enabled := c.PostForm("enabled") == "1" || strings.EqualFold(c.PostForm("enabled"), "true") || c.PostForm("enabled") == "on"
	maxTokens := 1024
	if raw := strings.TrimSpace(c.PostForm("max_output_tokens")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			h.renderAIPage(c, http.StatusBadRequest, "", "max_output_tokens must be an integer")
			return
		}
		maxTokens = parsed
	}
	temperature := 0.2
	if raw := strings.TrimSpace(c.PostForm("temperature")); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			h.renderAIPage(c, http.StatusBadRequest, "", "temperature must be a number")
			return
		}
		temperature = parsed
	}
	timeout := 60
	if raw := strings.TrimSpace(c.PostForm("timeout_seconds")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			h.renderAIPage(c, http.StatusBadRequest, "", "timeout_seconds must be an integer")
			return
		}
		timeout = parsed
	}
	input := ai.SettingsInput{
		Enabled:         enabled,
		Provider:        c.PostForm("provider"),
		BaseURL:         c.PostForm("base_url"),
		Model:           c.PostForm("model"),
		APIKey:          c.PostForm("api_key"),
		ClearAPIKey:     c.PostForm("clear_api_key") == "1" || c.PostForm("clear_api_key") == "on",
		APIVersion:      c.PostForm("api_version"),
		MaxOutputTokens: maxTokens,
		Temperature:     temperature,
		TimeoutSeconds:  timeout,
	}
	if _, err := h.AISettings.Save(c.Request.Context(), input, getAdminUsername(c)); err != nil {
		h.renderAIPage(c, http.StatusBadRequest, "", err.Error())
		return
	}
	h.renderAIPage(c, http.StatusOK, "AI provider settings saved.", "")
}

// AITest performs a minimal provider connectivity probe and renders a key-free result.
// POST /gui/ai/test
func (h *GUIHandler) AITest(c *gin.Context) {
	if !h.guiIsSuperAdmin(c) {
		c.String(http.StatusForbidden, `<div class="alert alert-danger">Only super-admins can test AI provider settings.</div>`)
		return
	}
	if h.AISettings == nil {
		c.HTML(http.StatusServiceUnavailable, "ai_test_result", gin.H{"Error": "AI settings service is not available."})
		return
	}
	result, err := h.AISettings.TestConnection(c.Request.Context())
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
