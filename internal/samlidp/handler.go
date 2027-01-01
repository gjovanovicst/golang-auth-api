package samlidp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/crewjam/saml"
	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// AppLookup resolves an application for admin API requests. *admin.Repository implements
// this interface.
type AppLookup interface {
	GetAppByID(id string) (*models.Application, error)
}

// AppOrgChecker checks the active organisation scope. *admin.Repository implements this
// interface.
type AppOrgChecker interface {
	AppBelongsToOrganization(appID, organizationID string) (bool, error)
}

// UserLookup loads the authenticated user needed for SAML attribute and access checks.
type UserLookup interface {
	GetUserByID(id string) (*models.User, error)
}

// Handler serves the admin API, the public SAML IdP endpoints and the service-provider
// SSO/SLO flow.
type Handler struct {
	Service     *Service
	Apps        AppLookup
	OrgChecker  AppOrgChecker
	Users       UserLookup
	State       LoginStateStore
	ReplayCache saml.AssertionReplayCache
}

// NewHandler creates the SAML IdP HTTP handler.
func NewHandler(service *Service, apps AppLookup, orgChecker AppOrgChecker) *Handler {
	return &Handler{Service: service, Apps: apps, OrgChecker: orgChecker}
}

func activeOrganizationIDString(c *gin.Context) string {
	raw, ok := c.Get(web.ActiveOrganizationIDKey)
	if !ok {
		return ""
	}
	organizationID, ok := raw.(uuid.UUID)
	if !ok || organizationID == uuid.Nil {
		return ""
	}
	return organizationID.String()
}

func (h *Handler) appForRequest(c *gin.Context) (*models.Application, bool) {
	appID := c.Param("id")
	if organizationID := activeOrganizationIDString(c); organizationID != "" && h.OrgChecker != nil {
		belongs, err := h.OrgChecker.AppBelongsToOrganization(appID, organizationID)
		if err != nil || !belongs {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
			return nil, false
		}
	}
	if h.Apps == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "Application lookup is unavailable"})
		return nil, false
	}
	app, err := h.Apps.GetAppByID(appID)
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Application not found"})
		return nil, false
	}
	return app, true
}

func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNotEnabled):
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Not found"})
	case errors.Is(err, ErrConflict):
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "A service provider with this entity_id already exists"})
	case errors.Is(err, ErrValidation):
		message := strings.TrimPrefix(err.Error(), "saml idp: validation: ")
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: message})
	case errors.Is(err, ErrEncryptionUnavailable):
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "SAML signing-key encryption is not configured"})
	default:
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "SAML IdP operation failed"})
	}
}

func (h *Handler) configResponse(appID uuid.UUID, config *models.SAMLIdPConfig) dto.SAMLIdPConfigResponse {
	response := dto.SAMLIdPConfigResponse{
		ApplicationID: appID.String(),
		EntityID:      h.Service.EffectiveEntityID(config, appID),
		MetadataURL:   h.Service.MetadataURL(appID),
		SSOURL:        h.Service.ssoURL(appID),
		SLOURL:        h.Service.sloURL(appID),
	}
	if config != nil {
		response.Configured = true
		response.Enabled = config.Enabled
		response.EntityIDOverride = config.EntityID
		response.CurrentKeyID = config.CurrentKeyID
		response.CertificatePEM = config.CurrentCertificatePEM
		response.PreviousKeyID = config.PreviousKeyID
		response.PreviousCertificatePEM = config.PreviousCertificatePEM
		response.PreviousKeyRetireAt = config.PreviousKeyRetireAt
	}
	return response
}

func serviceProviderResponse(provider models.SAMLServiceProvider) dto.SAMLServiceProviderResponse {
	mapping := map[string]string{}
	if len(provider.AttributeMapping) > 0 {
		_ = json.Unmarshal(provider.AttributeMapping, &mapping)
	}
	return dto.SAMLServiceProviderResponse{
		ID:               provider.ID.String(),
		ApplicationID:    provider.ApplicationID.String(),
		Name:             provider.Name,
		EntityID:         provider.EntityID,
		ACSURL:           provider.ACSURL,
		SLOURL:           provider.SLOURL,
		NameIDFormat:     provider.NameIDFormat,
		AttributeMapping: mapping,
		Enabled:          provider.Enabled,
		HasMetadata:      provider.MetadataXML != "",
		MetadataXML:      provider.MetadataXML,
		CreatedAt:        provider.CreatedAt,
		UpdatedAt:        provider.UpdatedAt,
	}
}

// GetConfig handles GET /admin/apps/:id/saml-idp.
// @Summary Get app SAML IdP configuration
// @Description Returns the app SAML IdP configuration, public certificate metadata and public URLs. Private keys are never returned.
// @Tags Admin - SAML IdP
// @Produce json
// @Param id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Success 200 {object} dto.SAMLIdPConfigResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp [get]
func (h *Handler) GetConfig(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	config, err := h.Service.GetConfig(c.Request.Context(), app.ID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.configResponse(app.ID, config))
}

// UpdateConfig handles PUT /admin/apps/:id/saml-idp.
// @Summary Update app SAML IdP configuration
// @Description Enables/disables the app SAML IdP and optionally sets an entity-ID override. Enabling generates the first signing key when needed.
// @Tags Admin - SAML IdP
// @Accept json
// @Produce json
// @Param id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Param request body dto.UpdateSAMLIdPConfigRequest true "SAML IdP configuration"
// @Success 200 {object} dto.SAMLIdPConfigResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp [put]
func (h *Handler) UpdateConfig(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	var req dto.UpdateSAMLIdPConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid SAML IdP configuration"})
		return
	}
	config, err := h.Service.UpdateConfig(c.Request.Context(), app.ID, req.Enabled, req.EntityID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.configResponse(app.ID, config))
}

// RotateKey handles POST /admin/apps/:id/saml-idp/rotate-key.
// @Summary Rotate app SAML IdP signing key
// @Description Generates a new signing key/certificate and keeps the previous public certificate in metadata for the overlap window.
// @Tags Admin - SAML IdP
// @Produce json
// @Param id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Success 200 {object} dto.SAMLIdPConfigResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 503 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/rotate-key [post]
func (h *Handler) RotateKey(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	config, err := h.Service.RotateKey(c.Request.Context(), app.ID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.configResponse(app.ID, config))
}

// ListServiceProviders handles GET /admin/apps/:id/saml-idp/service-providers.
// @Summary List SAML service providers for an app
// @Tags Admin - SAML IdP
// @Produce json
// @Param id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Success 200 {object} dto.SAMLServiceProviderListResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/service-providers [get]
func (h *Handler) ListServiceProviders(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	providers, err := h.Service.ListServiceProviders(c.Request.Context(), app.ID)
	if err != nil {
		writeError(c, err)
		return
	}
	response := make([]dto.SAMLServiceProviderResponse, 0, len(providers))
	for _, provider := range providers {
		response = append(response, serviceProviderResponse(provider))
	}
	c.JSON(http.StatusOK, dto.SAMLServiceProviderListResponse{ServiceProviders: response})
}

// CreateServiceProvider handles POST /admin/apps/:id/saml-idp/service-providers.
// @Summary Register a SAML service provider
// @Description Registers an SP from explicit values or validated SP metadata XML. SP entity IDs are unique per application.
// @Tags Admin - SAML IdP
// @Accept json
// @Produce json
// @Param id path string true "Application ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Param request body dto.SAMLServiceProviderRequest true "SAML service provider"
// @Success 201 {object} dto.SAMLServiceProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/service-providers [post]
func (h *Handler) CreateServiceProvider(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	var req dto.SAMLServiceProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid SAML service-provider payload"})
		return
	}
	provider, err := h.Service.CreateServiceProvider(c.Request.Context(), app.ID, serviceProviderInput(req))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, serviceProviderResponse(*provider))
}

// GetServiceProvider handles GET /admin/apps/:id/saml-idp/service-providers/:provider_id.
// @Summary Get a SAML service provider
// @Tags Admin - SAML IdP
// @Produce json
// @Param id path string true "Application ID"
// @Param provider_id path string true "Service provider ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Success 200 {object} dto.SAMLServiceProviderResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/service-providers/{provider_id} [get]
func (h *Handler) GetServiceProvider(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service-provider ID"})
		return
	}
	provider, err := h.Service.GetServiceProvider(c.Request.Context(), app.ID, providerID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, serviceProviderResponse(*provider))
}

// UpdateServiceProvider handles PUT /admin/apps/:id/saml-idp/service-providers/:provider_id.
// @Summary Update a SAML service provider
// @Tags Admin - SAML IdP
// @Accept json
// @Produce json
// @Param id path string true "Application ID"
// @Param provider_id path string true "Service provider ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Param request body dto.SAMLServiceProviderRequest true "SAML service provider"
// @Success 200 {object} dto.SAMLServiceProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/service-providers/{provider_id} [put]
func (h *Handler) UpdateServiceProvider(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service-provider ID"})
		return
	}
	var req dto.SAMLServiceProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid SAML service-provider payload"})
		return
	}
	provider, err := h.Service.UpdateServiceProvider(c.Request.Context(), app.ID, providerID, serviceProviderInput(req))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, serviceProviderResponse(*provider))
}

// DeleteServiceProvider handles DELETE /admin/apps/:id/saml-idp/service-providers/:provider_id.
// @Summary Delete a SAML service provider
// @Tags Admin - SAML IdP
// @Produce json
// @Param id path string true "Application ID"
// @Param provider_id path string true "Service provider ID"
// @Param X-Organization-ID header string false "Optional active organization scope"
// @Success 204
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/apps/{id}/saml-idp/service-providers/{provider_id} [delete]
func (h *Handler) DeleteServiceProvider(c *gin.Context) {
	app, ok := h.appForRequest(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid service-provider ID"})
		return
	}
	if err := h.Service.DeleteServiceProvider(c.Request.Context(), app.ID, providerID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func serviceProviderInput(req dto.SAMLServiceProviderRequest) ServiceProviderInput {
	return ServiceProviderInput{
		Name:             req.Name,
		EntityID:         req.EntityID,
		ACSURL:           req.ACSURL,
		SLOURL:           req.SLOURL,
		NameIDFormat:     req.NameIDFormat,
		AttributeMapping: req.AttributeMapping,
		Enabled:          req.Enabled,
		MetadataXML:      req.MetadataXML,
	}
}

// Metadata handles GET /saml/idp/:app_id/metadata. It is public because SAML SPs fetch
// IdP metadata without an admin API key or X-App-ID header.
// @Summary Get app SAML IdP metadata
// @Description Returns the public SAML 2.0 identity-provider metadata XML. No authentication or X-App-ID header is required.
// @Tags SAML IdP
// @Produce application/samlmetadata+xml
// @Param app_id path string true "Application ID"
// @Success 200 {string} string "SAML metadata XML"
// @Failure 404 {object} dto.ErrorResponse
// @Router /saml/idp/{app_id}/metadata [get]
func (h *Handler) Metadata(c *gin.Context) {
	applicationID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Not found"})
		return
	}
	metadata, err := h.Service.Metadata(c.Request.Context(), applicationID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound), errors.Is(err, ErrNotEnabled):
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Not found"})
		case errors.Is(err, ErrValidation), errors.Is(err, ErrEncryptionUnavailable):
			c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "SAML metadata is unavailable"})
		default:
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "SAML metadata is unavailable"})
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/samlmetadata+xml; charset=utf-8", metadata)
}
