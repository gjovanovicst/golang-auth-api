package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/email"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// toSuppressionResponse converts a model to its DTO representation.
func toSuppressionResponse(entry models.EmailSuppression) dto.EmailSuppressionResponse {
	response := dto.EmailSuppressionResponse{
		ID:        entry.ID.String(),
		AppID:     entry.AppID.String(),
		Email:     entry.Email,
		Reason:    entry.Reason,
		Source:    entry.Source,
		Note:      entry.Note,
		CreatedAt: entry.CreatedAt.UTC().Format(time.RFC3339),
	}
	if entry.ExpiresAt != nil {
		formatted := entry.ExpiresAt.UTC().Format(time.RFC3339)
		response.ExpiresAt = &formatted
	}
	return response
}

// ListEmailSuppressions returns the suppression list, optionally filtered by app and search.
// @Summary List suppressed addresses
// @Description Returns addresses that must not receive mail, newest first. Filter with app_id and q.
// @Tags Admin - Email Servers
// @Produce json
// @Param app_id query string false "Application ID"
// @Param q query string false "Search in address and note"
// @Param page query int false "Page number" default(1)
// @Param page_size query int false "Page size" default(20)
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.EmailSuppressionListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/email-suppressions [get]
func (h *Handler) ListEmailSuppressions(c *gin.Context) {
	var appID *uuid.UUID
	if raw := strings.TrimSpace(c.Query("app_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
			return
		}
		if !h.appInActiveOrganization(c, raw) {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
			return
		}
		appID = &parsed
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	entries, _, err := h.EmailService.ListSuppressions(appID, c.Query("q"), page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list suppressed addresses"})
		return
	}

	response := make([]dto.EmailSuppressionResponse, 0, len(entries))
	for _, entry := range entries {
		if !h.appInActiveOrganization(c, entry.AppID.String()) {
			continue
		}
		response = append(response, toSuppressionResponse(entry))
	}

	c.JSON(http.StatusOK, dto.EmailSuppressionListResponse{
		Suppressions: response,
		Total:        int64(len(response)),
		Page:         page,
		PageSize:     pageSize,
	})
}

// CreateEmailSuppression adds an address to the suppression list.
// @Summary Suppress an address
// @Description Adds or refreshes a suppression entry. Hard bounces and complaints are permanent; soft bounces may carry expires_at.
// @Tags Admin - Email Servers
// @Accept json
// @Produce json
// @Param request body dto.CreateEmailSuppressionRequest true "Suppression entry"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 201 {object} dto.EmailSuppressionResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/email-suppressions [post]
func (h *Handler) CreateEmailSuppression(c *gin.Context) {
	var req dto.CreateEmailSuppressionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	appID, err := uuid.Parse(req.AppID)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
		return
	}
	if !h.appInActiveOrganization(c, req.AppID) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
		return
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil {
		parsed, parseErr := time.Parse(time.RFC3339, *req.ExpiresAt)
		if parseErr != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "expires_at must be RFC 3339"})
			return
		}
		expiresAt = &parsed
	}

	entry, err := h.EmailService.Suppress(appID, req.Email, req.Reason, "admin-api", req.Note, expiresAt)
	if err != nil {
		if errors.Is(err, email.ErrInvalidSuppression) {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to store the suppression"})
		return
	}

	c.JSON(http.StatusCreated, toSuppressionResponse(*entry))
}

// DeleteEmailSuppression removes an address from the suppression list.
// @Summary Remove a suppression
// @Description Deletes one suppression entry; mail may be sent to the address again.
// @Tags Admin - Email Servers
// @Produce json
// @Param id path string true "Suppression ID"
// @Param X-Organization-ID header string false "Optional active organization scope (v2.0 tenancy)"
// @Success 200 {object} dto.MessageResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/email-suppressions/{id} [delete]
func (h *Handler) DeleteEmailSuppression(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid suppression ID"})
		return
	}
	var suppression models.EmailSuppression
	if err := h.Repo.DB.First(&suppression, "id = ?", id).Error; err != nil ||
		!h.appInActiveOrganization(c, suppression.AppID.String()) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Suppression not found"})
		return
	}

	if err := h.EmailService.RemoveSuppression(id); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove the suppression"})
		return
	}

	c.JSON(http.StatusOK, dto.MessageResponse{Message: "Suppression removed"})
}
