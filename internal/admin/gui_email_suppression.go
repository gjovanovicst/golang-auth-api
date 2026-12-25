package admin

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// suppressionView pairs a suppression with the application name for the table.
type suppressionView struct {
	models.EmailSuppression
	AppName string
}

// EmailSuppressionsPage renders the suppression list page.
// GET /gui/email-suppressions
func (h *GUIHandler) EmailSuppressionsPage(c *gin.Context) {
	c.HTML(http.StatusOK, "email_suppressions", gin.H{
		"CSRFToken": getCSRFToken(c),
	})
}

// EmailSuppressionForm renders the add form.
// GET /gui/email-suppressions/new
func (h *GUIHandler) EmailSuppressionForm(c *gin.Context) {
	h.renderSuppressionForm(c, http.StatusOK, "", "")
}

// EmailSuppressionList renders the table, filtered by ?q=.
// GET /gui/email-suppressions/list
func (h *GUIHandler) EmailSuppressionList(c *gin.Context) {
	h.renderSuppressionList(c, http.StatusOK, "", false)
}

// EmailSuppressionCreate adds an address and re-renders the table.
// POST /gui/email-suppressions
func (h *GUIHandler) EmailSuppressionCreate(c *gin.Context) {
	if h.EmailService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger m-3">Email service unavailable</div>`)
		return
	}

	appID, err := parseUUID(c.PostForm("app_id"))
	if err != nil {
		h.renderSuppressionForm(c, http.StatusBadRequest, "Select a valid application", c.PostForm("email"))
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		h.renderSuppressionForm(c, http.StatusNotFound, "Application not found", c.PostForm("email"))
		return
	}

	reason := strings.TrimSpace(c.PostForm("reason"))
	if reason == "" {
		reason = models.SuppressionReasonManual
	}

	var expiresAt *time.Time
	if raw := strings.TrimSpace(c.PostForm("expires_at")); raw != "" {
		parsed, parseErr := time.Parse("2006-01-02", raw)
		if parseErr != nil {
			h.renderSuppressionForm(c, http.StatusBadRequest, "Expiry must be a date (YYYY-MM-DD)", c.PostForm("email"))
			return
		}
		endOfDay := parsed.Add(24 * time.Hour)
		expiresAt = &endOfDay
	}

	if _, err := h.EmailService.Suppress(appID, c.PostForm("email"), reason, "gui", c.PostForm("note"), expiresAt); err != nil {
		h.renderSuppressionForm(c, http.StatusBadRequest, err.Error(), c.PostForm("email"))
		return
	}

	h.renderSuppressionList(c, http.StatusOK, "Address added to the suppression list.", false)
}

// EmailSuppressionDelete removes an entry and re-renders the table.
// DELETE /gui/email-suppressions/:id
func (h *GUIHandler) EmailSuppressionDelete(c *gin.Context) {
	if h.EmailService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger m-3">Email service unavailable</div>`)
		return
	}

	id, err := parseUUID(c.Param("id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger m-3">Invalid suppression ID</div>`)
		return
	}
	var suppression models.EmailSuppression
	if err := h.Repo.DB.First(&suppression, "id = ?", id).Error; err != nil ||
		!h.appInActiveOrganization(c, suppression.AppID.String()) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger m-3">Suppression not found</div>`)
		return
	}

	if err := h.EmailService.RemoveSuppression(id); err != nil {
		h.renderSuppressionList(c, http.StatusInternalServerError, "Failed to remove the suppression.", true)
		return
	}

	h.renderSuppressionList(c, http.StatusOK, "Suppression removed; mail may be sent to the address again.", false)
}

func (h *GUIHandler) renderSuppressionForm(c *gin.Context, status int, errMessage, email string) {
	apps, _ := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	c.HTML(status, "email_suppression_form", gin.H{
		"Apps":      apps,
		"Error":     errMessage,
		"Email":     email,
		"Reasons":   []string{models.SuppressionReasonManual, models.SuppressionReasonHardBounce, models.SuppressionReasonSoftBounce, models.SuppressionReasonComplaint},
		"CSRFToken": getCSRFToken(c),
	})
}

func (h *GUIHandler) renderSuppressionList(c *gin.Context, status int, flash string, flashIsError bool) {
	entries, _, err := h.EmailService.ListSuppressions(nil, strings.TrimSpace(c.Query("q")), 1, 100)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "email_suppression_list", gin.H{"Error": "Failed to load the suppression list."})
		return
	}

	appNames := map[string]string{}
	if apps, appErr := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c)); appErr == nil {
		for _, app := range apps {
			appNames[app.ID.String()] = app.Name
		}
	}

	views := make([]suppressionView, 0, len(entries))
	for _, entry := range entries {
		if !h.appInActiveOrganization(c, entry.AppID.String()) {
			continue
		}
		name := appNames[entry.AppID.String()]
		if name == "" {
			name = entry.AppID.String()
		}
		views = append(views, suppressionView{EmailSuppression: entry, AppName: name})
	}

	c.HTML(status, "email_suppression_list", gin.H{
		"Suppressions": views,
		"Total":        len(views),
		"Query":        strings.TrimSpace(c.Query("q")),
		"Flash":        flash,
		"FlashIsError": flashIsError,
		"CSRFToken":    getCSRFToken(c),
		"Page":         "suppressions",
	})
}

// parseUUID parses an ID from a form or path value.
func parseUUID(raw string) (uuid.UUID, error) {
	return uuid.Parse(strings.TrimSpace(raw))
}
