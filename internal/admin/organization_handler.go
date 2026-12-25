package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
)

func organizationResponse(organization *models.Organization, tenantCount int64) dto.OrganizationResponse {
	return dto.OrganizationResponse{
		ID:          organization.ID,
		Name:        organization.Name,
		Description: organization.Description,
		TenantCount: tenantCount,
		CreatedAt:   organization.CreatedAt,
		UpdatedAt:   organization.UpdatedAt,
	}
}

// CreateOrganization creates an organisation
// @Summary Create an organisation
// @Description Create a top-level organisation that owns tenants (v2.0 tenancy)
// @Tags Admin
// @Accept json
// @Produce json
// @Param   organization  body      dto.CreateOrganizationRequest  true  "Organisation data"
// @Success 201 {object} dto.OrganizationResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations [post]
func (h *Handler) CreateOrganization(c *gin.Context) {
	if !h.requireSuperAdmin(c) {
		return
	}
	var req dto.CreateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Organization name is required"})
		return
	}

	organization := &models.Organization{
		Name:        name,
		Description: strings.TrimSpace(req.Description),
	}
	if err := h.Repo.CreateOrganization(organization); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create organization"})
		return
	}

	c.JSON(http.StatusCreated, organizationResponse(organization, 0))
}

// ListOrganizations lists all organisations with pagination
// @Summary List all organisations
// @Description Retrieve a paginated list of organisations with their tenant counts
// @Tags Admin
// @Accept json
// @Produce json
// @Param   page       query     int     false  "Page number" default(1)
// @Param   page_size  query     int     false  "Page size" default(10)
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations [get]
func (h *Handler) ListOrganizations(c *gin.Context) {
	if !h.requireSuperAdmin(c) {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "10"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	organizations, total, err := h.Repo.ListOrganizationsWithTenantCount(page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list organizations"})
		return
	}

	response := make([]dto.OrganizationResponse, 0, len(organizations))
	for _, organization := range organizations {
		response = append(response, dto.OrganizationResponse{
			ID:          organization.ID,
			Name:        organization.Name,
			Description: organization.Description,
			TenantCount: organization.TenantCount,
			CreatedAt:   organization.CreatedAt,
			UpdatedAt:   organization.UpdatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"data":        response,
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": (total + int64(pageSize) - 1) / int64(pageSize),
	})
}

// GetOrganization returns one organisation
// @Summary Get an organisation
// @Description Retrieve one organisation with its tenant count
// @Tags Admin
// @Accept json
// @Produce json
// @Param   id   path      string  true  "Organization ID"
// @Success 200 {object} dto.OrganizationResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id} [get]
func (h *Handler) GetOrganization(c *gin.Context) {
	if !h.requireSuperAdmin(c) {
		return
	}
	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return
	}
	tenantCount, err := h.Repo.CountTenantsByOrganization(organization.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organization"})
		return
	}
	c.JSON(http.StatusOK, organizationResponse(organization, tenantCount))
}

// UpdateOrganization updates an organisation's name and description
// @Summary Update an organisation
// @Description Replace an organisation's name and description
// @Tags Admin
// @Accept json
// @Produce json
// @Param   id            path      string  true  "Organization ID"
// @Param   organization  body      dto.UpdateOrganizationRequest  true  "Organisation data"
// @Success 200 {object} dto.OrganizationResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id} [put]
func (h *Handler) UpdateOrganization(c *gin.Context) {
	if !h.requireSuperAdmin(c) {
		return
	}
	var req dto.UpdateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Organization name is required"})
		return
	}

	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return
	}
	if err := h.Repo.UpdateOrganization(organization.ID.String(), name, strings.TrimSpace(req.Description)); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update organization"})
		return
	}

	updated, err := h.Repo.GetOrganizationByID(organization.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load organization"})
		return
	}
	tenantCount, _ := h.Repo.CountTenantsByOrganization(organization.ID.String())
	c.JSON(http.StatusOK, organizationResponse(updated, tenantCount))
}

// DeleteOrganization deletes an organisation when it owns no tenants
// @Summary Delete an organisation
// @Description Delete an organisation. Returns 409 while the organisation still owns tenants.
// @Tags Admin
// @Accept json
// @Produce json
// @Param   id   path      string  true  "Organization ID"
// @Success 204
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id} [delete]
func (h *Handler) DeleteOrganization(c *gin.Context) {
	if !h.requireSuperAdmin(c) {
		return
	}
	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return
	}
	tenantCount, err := h.Repo.CountTenantsByOrganization(organization.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete organization"})
		return
	}
	if tenantCount > 0 {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Cannot delete an organization that still owns tenants"})
		return
	}
	if err := h.Repo.DeleteOrganization(organization.ID.String()); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to delete organization"})
		return
	}
	c.Status(http.StatusNoContent)
}
