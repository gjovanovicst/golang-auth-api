package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/scim"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
)

func scimTokenResponse(token *models.SCIMToken) dto.SCIMTokenResponse {
	return dto.SCIMTokenResponse{
		ID:             token.ID.String(),
		OrganizationID: token.OrganizationID.String(),
		Label:          token.Label,
		TokenPrefix:    token.TokenPrefix,
		CreatedBy:      token.CreatedBy,
		LastUsedAt:     token.LastUsedAt,
		RevokedAt:      token.RevokedAt,
		CreatedAt:      token.CreatedAt,
	}
}

func (h *Handler) scimTokenOrganization(c *gin.Context) (string, bool) {
	if !h.requireSuperAdmin(c) {
		return "", false
	}
	if h.SCIMService == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "SCIM service is not available"})
		return "", false
	}
	organizationID := activeOrganizationIDString(c)
	if strings.TrimSpace(organizationID) == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "X-Organization-ID (active organization) is required for SCIM tokens"})
		return "", false
	}
	return organizationID, true
}

func writeSCIMTokenError(c *gin.Context, err error) {
	var apiErr *scim.APIError
	if errors.As(err, &apiErr) {
		c.JSON(apiErr.Status, dto.ErrorResponse{Error: apiErr.Detail})
		return
	}
	c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "SCIM token operation failed"})
}

// ListSCIMTokens lists the SCIM bearer tokens of the active organisation.
// @Summary List SCIM tokens
// @Description Lists organisation-scoped SCIM bearer tokens (hashes are never returned). Super-admin key plus X-Organization-ID required.
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-tokens [get]
func (h *Handler) ListSCIMTokens(c *gin.Context) {
	organizationID, ok := h.scimTokenOrganization(c)
	if !ok {
		return
	}
	tokens, err := h.SCIMService.ListTokens(organizationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list SCIM tokens"})
		return
	}
	response := make([]dto.SCIMTokenResponse, 0, len(tokens))
	for i := range tokens {
		response = append(response, scimTokenResponse(&tokens[i]))
	}
	c.JSON(http.StatusOK, gin.H{"tokens": response})
}

// CreateSCIMToken creates a SCIM bearer token; the plaintext is returned only here.
// @Summary Create SCIM token
// @Tags Admin - SCIM
// @Accept json
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param request body dto.CreateSCIMTokenRequest true "Token label"
// @Success 201 {object} dto.CreateSCIMTokenResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-tokens [post]
func (h *Handler) CreateSCIMToken(c *gin.Context) {
	organizationID, ok := h.scimTokenOrganization(c)
	if !ok {
		return
	}
	var req dto.CreateSCIMTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	token, plaintext, err := h.SCIMService.CreateToken(organizationID, req.Label, "admin-api")
	if err != nil {
		writeSCIMTokenError(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.CreateSCIMTokenResponse{
		Token:             plaintext,
		SCIMTokenResponse: scimTokenResponse(token),
	})
}

// RotateSCIMToken replaces a SCIM bearer token's secret; the old token stops working.
// @Summary Rotate SCIM token
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "SCIM token ID"
// @Success 200 {object} dto.CreateSCIMTokenResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-tokens/{id}/rotate [post]
func (h *Handler) RotateSCIMToken(c *gin.Context) {
	organizationID, ok := h.scimTokenOrganization(c)
	if !ok {
		return
	}
	token, plaintext, err := h.SCIMService.RotateToken(organizationID, c.Param("id"), "admin-api")
	if err != nil {
		writeSCIMTokenError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.CreateSCIMTokenResponse{
		Token:             plaintext,
		SCIMTokenResponse: scimTokenResponse(token),
	})
}

// RevokeSCIMToken revokes a SCIM bearer token.
// @Summary Revoke SCIM token
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "SCIM token ID"
// @Success 204
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-tokens/{id} [delete]
func (h *Handler) RevokeSCIMToken(c *gin.Context) {
	organizationID, ok := h.scimTokenOrganization(c)
	if !ok {
		return
	}
	if err := h.SCIMService.RevokeToken(organizationID, c.Param("id"), "admin-api"); err != nil {
		writeSCIMTokenError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
