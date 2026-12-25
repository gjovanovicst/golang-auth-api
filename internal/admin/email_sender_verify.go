package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/email/sendercheck"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/google/uuid"
)

// senderCheckResponse keeps sendercheck.Report referenced in this package so swag can
// resolve the response type used in the annotations below.
type senderCheckResponse = sendercheck.Report

// VerifySenderDomain runs SPF, DKIM and DMARC checks for an SMTP config's From address.
// @Summary Verify the sender domain of an SMTP config
// @Description Looks up the SPF, DKIM (common selectors) and DMARC records for the From domain and stores the report. A report younger than one hour is reused unless refresh=true.
// @Tags Admin - Email Servers
// @Produce json
// @Param id path string true "Config ID"
// @Param refresh query bool false "Force a new DNS lookup"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} sendercheck.Report
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/email-servers/{id}/verify-sender [post]
func (h *Handler) VerifySenderDomain(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid config ID"})
		return
	}

	config, err := h.EmailService.GetServerConfigByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the email server config"})
		return
	}
	if config == nil || !h.emailServerInActiveOrganization(c, config) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Email server config not found"})
		return
	}

	force := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")

	report, err := h.EmailService.VerifySenderDomain(c.Request.Context(), config, force)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Sender verification failed"})
		return
	}

	c.JSON(http.StatusOK, report)
}

// EmailServerVerifySender runs the checks and renders the result inside the email server
// page, so an operator can see why mail from this domain may fail.
// POST /gui/email-servers/:id/verify-sender
func (h *GUIHandler) EmailServerVerifySender(c *gin.Context) {
	if h.EmailService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger m-3">Email service unavailable</div>`)
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger m-3">Invalid config ID</div>`)
		return
	}

	config, err := h.EmailService.GetServerConfigByID(id)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "email_sender_check", gin.H{"Error": "Failed to load the SMTP config"})
		return
	}
	if config == nil || !h.emailServerInActiveOrganization(c, config) {
		c.HTML(http.StatusNotFound, "email_sender_check", gin.H{"Error": "SMTP config not found"})
		return
	}

	force := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")

	report, err := h.EmailService.VerifySenderDomain(c.Request.Context(), config, force)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "email_sender_check", gin.H{"Error": "Sender verification failed"})
		return
	}

	c.HTML(http.StatusOK, "email_sender_check", gin.H{
		"Report":    report,
		"Config":    config,
		"CSRFToken": getCSRFToken(c),
	})
}
