package admin

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/provisioning"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func scimTargetResponse(target *models.SCIMTarget) dto.SCIMTargetResponse {
	response := dto.SCIMTargetResponse{
		ID:              target.ID.String(),
		OrganizationID:  target.OrganizationID.String(),
		Name:            target.Name,
		BaseURL:         target.BaseURL,
		Scope:           target.Scope,
		TeamIDs:         make([]string, 0, len(target.Teams)),
		DeleteOnRemoval: target.DeleteOnRemoval,
		Enabled:         target.Enabled,
		CreatedBy:       target.CreatedBy,
		CreatedAt:       target.CreatedAt,
		UpdatedAt:       target.UpdatedAt,
	}
	if target.ApplicationID != nil {
		response.ApplicationID = target.ApplicationID.String()
	}
	for _, team := range target.Teams {
		response.TeamIDs = append(response.TeamIDs, team.TeamID.String())
	}
	return response
}

func scimTargetInput(req dto.SCIMTargetRequest) provisioning.TargetInput {
	return provisioning.TargetInput{
		Name: req.Name, BaseURL: req.BaseURL, Credential: req.Credential, Scope: req.Scope,
		ApplicationID: req.ApplicationID, TeamIDs: req.TeamIDs,
		DeleteOnRemoval: req.DeleteOnRemoval, Enabled: req.Enabled,
	}
}

// scimTargetError maps a service error to a status and a message that is safe to show.
func scimTargetError(err error) (int, string) {
	var inputErr *provisioning.InputError
	switch {
	case errors.As(err, &inputErr):
		return http.StatusBadRequest, inputErr.Message
	case errors.Is(err, provisioning.ErrTargetNotFound):
		return http.StatusNotFound, err.Error()
	case errors.Is(err, provisioning.ErrTargetNameTaken), errors.Is(err, provisioning.ErrTargetLimit):
		return http.StatusConflict, err.Error()
	case errors.Is(err, provisioning.ErrEncryptionDisabled):
		return http.StatusInternalServerError, err.Error()
	default:
		return http.StatusInternalServerError, "The SCIM target operation failed"
	}
}

func writeSCIMTargetError(c *gin.Context, err error) {
	status, message := scimTargetError(err)
	c.JSON(status, dto.ErrorResponse{Error: message})
}

func (h *Handler) scimTargetOrganization(c *gin.Context) (uuid.UUID, bool) {
	if !h.requireSuperAdmin(c) {
		return uuid.Nil, false
	}
	if h.ProvisioningService == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "SCIM provisioning is not available"})
		return uuid.Nil, false
	}
	organizationID := activeOrganizationID(c)
	if organizationID == uuid.Nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "X-Organization-ID (active organization) is required for SCIM targets"})
		return uuid.Nil, false
	}
	return organizationID, true
}

// scimTargetScope also reads the target ID from the path.
func (h *Handler) scimTargetScope(c *gin.Context) (organizationID, targetID uuid.UUID, ok bool) {
	organizationID, ok = h.scimTargetOrganization(c)
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeSCIMTargetError(c, provisioning.ErrTargetNotFound)
		return uuid.Nil, uuid.Nil, false
	}
	return organizationID, targetID, true
}

// ListSCIMTargets lists the outbound SCIM targets of the active organisation.
// @Summary List SCIM targets
// @Description Lists the external SCIM 2.0 servers that receive users of the organisation. Credentials are never returned. Super-admin key plus X-Organization-ID required.
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Success 200 {object} dto.SCIMTargetListResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets [get]
func (h *Handler) ListSCIMTargets(c *gin.Context) {
	organizationID, ok := h.scimTargetOrganization(c)
	if !ok {
		return
	}
	targets, err := h.ProvisioningService.ListTargets(organizationID)
	if err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	response := dto.SCIMTargetListResponse{Targets: make([]dto.SCIMTargetResponse, 0, len(targets))}
	for i := range targets {
		response.Targets = append(response.Targets, scimTargetResponse(&targets[i]))
	}
	c.JSON(http.StatusOK, response)
}

// GetSCIMTarget returns one outbound SCIM target.
// @Summary Get SCIM target
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "Target ID"
// @Success 200 {object} dto.SCIMTargetResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets/{id} [get]
func (h *Handler) GetSCIMTarget(c *gin.Context) {
	organizationID, targetID, ok := h.scimTargetScope(c)
	if !ok {
		return
	}
	target, err := h.ProvisioningService.GetTarget(organizationID, targetID)
	if err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	c.JSON(http.StatusOK, scimTargetResponse(target))
}

// CreateSCIMTarget stores an outbound SCIM target.
// @Summary Create SCIM target
// @Description Stores an external SCIM 2.0 server. The bearer credential is encrypted and write-only. HTTPS and a public address are required, except for hosts in SCIM_ALLOW_PRIVATE_HOSTS.
// @Tags Admin - SCIM
// @Accept json
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param request body dto.SCIMTargetRequest true "Target"
// @Success 201 {object} dto.SCIMTargetResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets [post]
func (h *Handler) CreateSCIMTarget(c *gin.Context) {
	organizationID, ok := h.scimTargetOrganization(c)
	if !ok {
		return
	}
	var req dto.SCIMTargetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	target, err := h.ProvisioningService.CreateTarget(organizationID, scimTargetInput(req), "admin-api")
	if err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	c.JSON(http.StatusCreated, scimTargetResponse(target))
}

// UpdateSCIMTarget changes an outbound SCIM target.
// @Summary Update SCIM target
// @Description Fields that are left out keep their value. A new base_url needs the credential again.
// @Tags Admin - SCIM
// @Accept json
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "Target ID"
// @Param request body dto.SCIMTargetRequest true "Changes"
// @Success 200 {object} dto.SCIMTargetResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets/{id} [put]
func (h *Handler) UpdateSCIMTarget(c *gin.Context) {
	organizationID, targetID, ok := h.scimTargetScope(c)
	if !ok {
		return
	}
	var req dto.SCIMTargetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	target, err := h.ProvisioningService.UpdateTarget(organizationID, targetID, scimTargetInput(req))
	if err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	c.JSON(http.StatusOK, scimTargetResponse(target))
}

// DeleteSCIMTarget removes an outbound SCIM target.
// @Summary Delete SCIM target
// @Description Removes the target and its credential. Accounts at the external server are not changed.
// @Tags Admin - SCIM
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "Target ID"
// @Success 204 "Deleted"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets/{id} [delete]
func (h *Handler) DeleteSCIMTarget(c *gin.Context) {
	organizationID, targetID, ok := h.scimTargetScope(c)
	if !ok {
		return
	}
	if err := h.ProvisioningService.DeleteTarget(organizationID, targetID); err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// TestSCIMTarget checks the connection to an outbound SCIM target.
// @Summary Test SCIM target
// @Description Reads ServiceProviderConfig and runs one user lookup with the stored credential. Nothing is changed at the server. A failed test is a 200 response with ok=false.
// @Tags Admin - SCIM
// @Produce json
// @Param X-Organization-ID header string true "Active organization scope"
// @Param id path string true "Target ID"
// @Success 200 {object} dto.SCIMTargetTestResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/scim-targets/{id}/test [post]
func (h *Handler) TestSCIMTarget(c *gin.Context) {
	organizationID, targetID, ok := h.scimTargetScope(c)
	if !ok {
		return
	}
	outcome, err := h.ProvisioningService.TestTarget(c.Request.Context(), organizationID, targetID)
	if err != nil {
		writeSCIMTargetError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.SCIMTargetTestResponse{
		OK: outcome == provisioning.OutcomeOK, Outcome: string(outcome), Message: outcome.Message(),
	})
}
