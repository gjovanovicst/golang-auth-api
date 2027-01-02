package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func (h *Handler) ssoOrganization(c *gin.Context) (*models.Organization, bool) {
	if h.SSOService == nil {
		c.JSON(http.StatusServiceUnavailable, dto.ErrorResponse{Error: "Enterprise SSO is not available"})
		return nil, false
	}
	organizationID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid organization ID"})
		return nil, false
	}
	organization, err := h.Repo.GetOrganizationByID(organizationID.String())
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return nil, false
	}
	if active := activeOrganizationID(c); active != uuid.Nil && active != organization.ID {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "organization does not match the active organization"})
		return nil, false
	}
	c.Set(web.ActiveOrganizationIDKey, organization.ID)
	c.Set(web.ActiveOrganizationNameKey, organization.Name)
	return organization, true
}

func writeSSOError(c *gin.Context, err error, fallback string) {
	if errors.Is(err, orgsso.ErrDomainTaken) || errors.Is(err, orgsso.ErrProviderNameTaken) {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: err.Error()})
		return
	}
	if errors.Is(err, orgsso.ErrDomainNotFound) || errors.Is(err, orgsso.ErrProviderNotFound) || errors.Is(err, orgsso.ErrPolicyNotFound) {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: err.Error()})
		return
	}
	var inputErr *orgsso.InputError
	if errors.As(err, &inputErr) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: inputErr.Message})
		return
	}
	if errors.Is(err, orgsso.ErrEncryptionDisabled) {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: fallback})
}

func ssoDomainResponse(domain models.OrganizationDomain) dto.OrganizationDomainResponse {
	return dto.OrganizationDomainResponse{
		ID:                 domain.ID.String(),
		OrganizationID:     domain.OrganizationID.String(),
		Domain:             domain.Domain,
		Verified:           domain.VerifiedAt != nil,
		VerifiedAt:         domain.VerifiedAt,
		VerificationRecord: "_authapi-verify." + domain.Domain,
		VerificationValue:  "authapi-domain-verification=" + domain.VerificationToken,
		CreatedAt:          domain.CreatedAt,
		UpdatedAt:          domain.UpdatedAt,
	}
}

func ssoProviderResponse(provider models.OrganizationSSOProvider, service *orgsso.Service) dto.OrganizationSSOProviderResponse {
	defaultTeamID := ""
	if provider.DefaultTeamID != nil {
		defaultTeamID = provider.DefaultTeamID.String()
	}
	response := dto.OrganizationSSOProviderResponse{
		ID:                     provider.ID.String(),
		OrganizationID:         provider.OrganizationID.String(),
		Kind:                   provider.Kind,
		Name:                   provider.Name,
		Enabled:                provider.Enabled,
		JITEnabled:             provider.JITEnabled,
		DefaultTeamID:          defaultTeamID,
		AllowedEmailDomains:    orgsso.ProviderAllowedDomains(&provider),
		OIDCIssuer:             provider.OIDCIssuer,
		OIDCDiscoveryURL:       provider.OIDCDiscoveryURL,
		OIDCClientID:           provider.OIDCClientID,
		OIDCClientSecretStored: len(provider.OIDCClientSecretEnc) > 0,
		OIDCRedirectURI:        service.OIDCRedirectURI(),
		OIDCScopes:             orgsso.ProviderScopes(&provider),
		OIDCEmailClaim:         provider.OIDCEmailClaim,
		OIDCGroupsClaim:        provider.OIDCGroupsClaim,
		SAMLIdPEntityID:        provider.SAMLIdPEntityID,
		SAMLSsoURL:             provider.SAMLSsoURL,
		SAMLSloURL:             provider.SAMLSloURL,
		SAMLNameIDFormat:       provider.SAMLNameIDFormat,
		SAMLCertificateCount:   orgsso.ProviderSAMLCertificateCount(&provider),
		SAMLMetadataStored:     provider.SAMLMetadataXML != "",
		SAMLMetadataURL:        service.SAMLMetadataURL(provider.ID),
		SAMLACSURL:             service.SAMLACSURL(provider.ID),
		CreatedAt:              provider.CreatedAt,
		UpdatedAt:              provider.UpdatedAt,
	}
	return response
}

func ssoBrandingResponse(organization *models.Organization, branding *models.OrganizationSSOBranding) dto.OrganizationSSOBrandingResponse {
	response := dto.OrganizationSSOBrandingResponse{
		OrganizationID:       organization.ID.String(),
		OrganizationName:     organization.Name,
		EffectiveDisplayName: organization.Name,
	}
	if branding == nil {
		return response
	}
	response.DisplayName = branding.DisplayName
	response.LogoURL = branding.LogoURL
	response.PrimaryColor = branding.PrimaryColor
	response.SecondaryColor = branding.SecondaryColor
	response.HasBranding = branding.DisplayName != "" || branding.LogoURL != "" ||
		branding.PrimaryColor != "" || branding.SecondaryColor != ""
	if branding.DisplayName != "" {
		response.EffectiveDisplayName = branding.DisplayName
	}
	if !branding.UpdatedAt.IsZero() {
		updatedAt := branding.UpdatedAt
		response.UpdatedAt = &updatedAt
	}
	return response
}

func oidcInputFromRequest(req dto.CreateOIDCProviderRequest) (orgsso.OIDCProviderInput, error) {
	var defaultTeam *uuid.UUID
	if value := strings.TrimSpace(req.DefaultTeamID); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			return orgsso.OIDCProviderInput{}, errors.New("Invalid default_team_id")
		}
		defaultTeam = &parsed
	}
	return orgsso.OIDCProviderInput{
		Name:                req.Name,
		Enabled:             req.Enabled,
		JITEnabled:          req.JITEnabled,
		DefaultTeamID:       defaultTeam,
		AllowedEmailDomains: req.AllowedEmailDomains,
		Issuer:              req.Issuer,
		DiscoveryURL:        req.DiscoveryURL,
		ClientID:            req.ClientID,
		ClientSecret:        req.ClientSecret,
		Scopes:              req.Scopes,
		EmailClaim:          req.EmailClaim,
		GroupsClaim:         req.GroupsClaim,
	}, nil
}

func oidcInputFromUpdateRequest(req dto.UpdateOIDCProviderRequest) (orgsso.OIDCProviderInput, error) {
	var defaultTeam *uuid.UUID
	if value := strings.TrimSpace(req.DefaultTeamID); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			return orgsso.OIDCProviderInput{}, errors.New("Invalid default_team_id")
		}
		defaultTeam = &parsed
	}
	return orgsso.OIDCProviderInput{
		Name:                req.Name,
		Enabled:             req.Enabled,
		JITEnabled:          req.JITEnabled,
		DefaultTeamID:       defaultTeam,
		AllowedEmailDomains: req.AllowedEmailDomains,
		Issuer:              req.Issuer,
		DiscoveryURL:        req.DiscoveryURL,
		ClientID:            req.ClientID,
		ClientSecret:        req.ClientSecret,
		Scopes:              req.Scopes,
		EmailClaim:          req.EmailClaim,
		GroupsClaim:         req.GroupsClaim,
	}, nil
}

func samlInputFromRequest(req dto.CreateSAMLProviderRequest) (orgsso.SAMLProviderInput, error) {
	var defaultTeam *uuid.UUID
	if value := strings.TrimSpace(req.DefaultTeamID); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			return orgsso.SAMLProviderInput{}, errors.New("Invalid default_team_id")
		}
		defaultTeam = &parsed
	}
	return orgsso.SAMLProviderInput{
		Name: req.Name, Enabled: req.Enabled, JITEnabled: req.JITEnabled,
		DefaultTeamID: defaultTeam, AllowedEmailDomains: req.AllowedEmailDomains,
		MetadataXML: req.MetadataXML, NameIDFormat: req.NameIDFormat,
	}, nil
}

func samlInputFromUpdateRequest(req dto.UpdateSAMLProviderRequest) (orgsso.SAMLProviderInput, error) {
	var defaultTeam *uuid.UUID
	if value := strings.TrimSpace(req.DefaultTeamID); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			return orgsso.SAMLProviderInput{}, errors.New("Invalid default_team_id")
		}
		defaultTeam = &parsed
	}
	return orgsso.SAMLProviderInput{
		Name: req.Name, Enabled: req.Enabled, JITEnabled: req.JITEnabled,
		DefaultTeamID: defaultTeam, AllowedEmailDomains: req.AllowedEmailDomains,
		MetadataXML: req.MetadataXML, NameIDFormat: req.NameIDFormat,
	}, nil
}

func ssoPolicyResponse(policy models.OrganizationSSOPolicy) dto.OrganizationSSOPolicyResponse {
	appID := ""
	if policy.AppID != nil {
		appID = policy.AppID.String()
	}
	return dto.OrganizationSSOPolicyResponse{
		ID: policy.ID.String(), OrganizationID: policy.OrganizationID.String(),
		AppID: appID, Mode: policy.Mode, CreatedAt: policy.CreatedAt, UpdatedAt: policy.UpdatedAt,
	}
}

// ListOrganizationSSOPolicies lists the organisation default and app-specific SSO policy.
// @Summary List organisation SSO policies
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {array} dto.OrganizationSSOPolicyResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-policies [get]
func (h *Handler) ListOrganizationSSOPolicies(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	policies, err := h.SSOService.ListPolicies(organization.ID)
	if err != nil {
		writeSSOError(c, err, "Failed to list SSO policies")
		return
	}
	response := make([]dto.OrganizationSSOPolicyResponse, 0, len(policies))
	for _, policy := range policies {
		response = append(response, ssoPolicyResponse(policy))
	}
	c.JSON(http.StatusOK, response)
}

// SetOrganizationSSOPolicy upserts the organisation default or an app-specific policy.
// @Summary Set organisation SSO policy
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.SetOrganizationSSOPolicyRequest true "Policy mode"
// @Success 200 {object} dto.OrganizationSSOPolicyResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-policies [put]
func (h *Handler) SetOrganizationSSOPolicy(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	var req dto.SetOrganizationSSOPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	var appID *uuid.UUID
	if strings.TrimSpace(req.AppID) != "" {
		parsed, err := uuid.Parse(req.AppID)
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid app_id"})
			return
		}
		appID = &parsed
	}
	policy, err := h.SSOService.SetPolicy(organization.ID, appID, req.Mode)
	if err != nil {
		writeSSOError(c, err, "Failed to set SSO policy")
		return
	}
	c.JSON(http.StatusOK, ssoPolicyResponse(*policy))
}

// DeleteOrganizationSSOPolicy removes an org/app policy override.
// @Summary Delete organisation SSO policy
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param policy_id path string true "Policy ID"
// @Success 200 {object} map[string]string
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-policies/{policy_id} [delete]
func (h *Handler) DeleteOrganizationSSOPolicy(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	policyID, err := uuid.Parse(c.Param("policy_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid policy ID"})
		return
	}
	if err := h.SSOService.DeletePolicy(organization.ID, policyID); err != nil {
		writeSSOError(c, err, "Failed to delete SSO policy")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "SSO policy deleted"})
}

// ListOrganizationDomains lists the DNS verification challenges/domains of an organisation.
// @Summary List organisation domains
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {array} dto.OrganizationDomainResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/domains [get]
func (h *Handler) ListOrganizationDomains(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	domains, err := h.SSOService.ListDomains(organization.ID)
	if err != nil {
		writeSSOError(c, err, "Failed to list organization domains")
		return
	}
	response := make([]dto.OrganizationDomainResponse, 0, len(domains))
	for _, domain := range domains {
		response = append(response, ssoDomainResponse(domain))
	}
	c.JSON(http.StatusOK, response)
}

// CreateOrganizationDomain claims an email domain and returns the DNS TXT challenge.
// @Summary Claim organisation domain
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.CreateOrganizationDomainRequest true "Domain"
// @Success 201 {object} dto.OrganizationDomainResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/domains [post]
func (h *Handler) CreateOrganizationDomain(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	var req dto.CreateOrganizationDomainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	domain, err := h.SSOService.CreateDomain(organization.ID, req.Domain)
	if err != nil {
		writeSSOError(c, err, "Failed to create organization domain")
		return
	}
	c.JSON(http.StatusCreated, ssoDomainResponse(*domain))
}

// VerifyOrganizationDomain checks the DNS TXT challenge for a claimed domain.
// @Summary Verify organisation domain
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param domain_id path string true "Domain ID"
// @Success 200 {object} dto.OrganizationDomainResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/domains/{domain_id}/verify [post]
func (h *Handler) VerifyOrganizationDomain(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	domainID, err := uuid.Parse(c.Param("domain_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid domain ID"})
		return
	}
	domain, err := h.SSOService.VerifyDomain(c.Request.Context(), organization.ID, domainID)
	if err != nil {
		writeSSOError(c, err, "Failed to verify organization domain")
		return
	}
	c.JSON(http.StatusOK, ssoDomainResponse(*domain))
}

// DeleteOrganizationDomain deletes an unverified or unused domain claim.
// @Summary Delete organisation domain
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param domain_id path string true "Domain ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/domains/{domain_id} [delete]
func (h *Handler) DeleteOrganizationDomain(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	domainID, err := uuid.Parse(c.Param("domain_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid domain ID"})
		return
	}
	if err := h.SSOService.DeleteDomain(organization.ID, domainID); err != nil {
		writeSSOError(c, err, "Failed to delete organization domain")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Organization domain deleted"})
}

// ListOrganizationSSOProviders lists the organisation's upstream identity providers.
// @Summary List organisation SSO providers
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {array} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers [get]
func (h *Handler) ListOrganizationSSOProviders(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providers, err := h.SSOService.ListProviders(organization.ID)
	if err != nil {
		writeSSOError(c, err, "Failed to list SSO providers")
		return
	}
	response := make([]dto.OrganizationSSOProviderResponse, 0, len(providers))
	for _, provider := range providers {
		response = append(response, ssoProviderResponse(provider, h.SSOService))
	}
	c.JSON(http.StatusOK, response)
}

// CreateOrganizationSSOProvider creates an upstream OIDC provider.
// @Summary Create organisation OIDC provider
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.CreateOIDCProviderRequest true "OIDC provider configuration"
// @Success 201 {object} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers [post]
func (h *Handler) CreateOrganizationSSOProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	var req dto.CreateOIDCProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	input, err := oidcInputFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	provider, err := h.SSOService.CreateOIDCProvider(c.Request.Context(), organization.ID, input)
	if err != nil {
		writeSSOError(c, err, "Failed to create SSO provider")
		return
	}
	c.JSON(http.StatusCreated, ssoProviderResponse(*provider, h.SSOService))
}

// CreateOrganizationSAMLProvider creates a SAML 2.0 SP provider from IdP metadata.
// @Summary Create organisation SAML provider
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.CreateSAMLProviderRequest true "SAML provider configuration"
// @Success 201 {object} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/saml [post]
func (h *Handler) CreateOrganizationSAMLProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	var req dto.CreateSAMLProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	input, err := samlInputFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	provider, err := h.SSOService.CreateSAMLProvider(organization.ID, input)
	if err != nil {
		writeSSOError(c, err, "Failed to create SAML provider")
		return
	}
	c.JSON(http.StatusCreated, ssoProviderResponse(*provider, h.SSOService))
}

// UpdateOrganizationSAMLProvider updates a SAML provider; empty idp_metadata_xml keeps the
// stored metadata.
// @Summary Update organisation SAML provider
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param provider_id path string true "Provider ID"
// @Param request body dto.UpdateSAMLProviderRequest true "SAML provider configuration"
// @Success 200 {object} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/{provider_id}/saml [put]
func (h *Handler) UpdateOrganizationSAMLProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid provider ID"})
		return
	}
	var req dto.UpdateSAMLProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	input, err := samlInputFromUpdateRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	provider, err := h.SSOService.UpdateSAMLProvider(organization.ID, providerID, input)
	if err != nil {
		writeSSOError(c, err, "Failed to update SAML provider")
		return
	}
	c.JSON(http.StatusOK, ssoProviderResponse(*provider, h.SSOService))
}

// GetOrganizationSSOProvider returns one provider without secret material.
// @Summary Get organisation SSO provider
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param provider_id path string true "Provider ID"
// @Success 200 {object} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/{provider_id} [get]
func (h *Handler) GetOrganizationSSOProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid provider ID"})
		return
	}
	provider, err := h.SSOService.GetProvider(organization.ID, providerID)
	if err != nil {
		writeSSOError(c, err, "Failed to load SSO provider")
		return
	}
	if provider == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "SSO provider not found"})
		return
	}
	c.JSON(http.StatusOK, ssoProviderResponse(*provider, h.SSOService))
}

// UpdateOrganizationSSOProvider updates an OIDC provider; an empty client_secret keeps the
// stored ciphertext.
// @Summary Update organisation OIDC provider
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param provider_id path string true "Provider ID"
// @Param request body dto.UpdateOIDCProviderRequest true "OIDC provider configuration"
// @Success 200 {object} dto.OrganizationSSOProviderResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/{provider_id} [put]
func (h *Handler) UpdateOrganizationSSOProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid provider ID"})
		return
	}
	var req dto.UpdateOIDCProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	input, err := oidcInputFromUpdateRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	provider, err := h.SSOService.UpdateOIDCProvider(c.Request.Context(), organization.ID, providerID, input)
	if err != nil {
		writeSSOError(c, err, "Failed to update SSO provider")
		return
	}
	c.JSON(http.StatusOK, ssoProviderResponse(*provider, h.SSOService))
}

// DeleteOrganizationSSOProvider removes an upstream provider. Existing identities stay but
// are no longer linked to it.
// @Summary Delete organisation SSO provider
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param provider_id path string true "Provider ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/{provider_id} [delete]
func (h *Handler) DeleteOrganizationSSOProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid provider ID"})
		return
	}
	if err := h.SSOService.DeleteProvider(organization.ID, providerID); err != nil {
		writeSSOError(c, err, "Failed to delete SSO provider")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "SSO provider deleted"})
}

// TestOrganizationSSOProvider performs discovery and JWKS verification without exchanging
// a token.
// @Summary Test organisation OIDC provider
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param provider_id path string true "Provider ID"
// @Success 200 {object} dto.OIDCProviderTestResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-providers/{provider_id}/test [post]
func (h *Handler) TestOrganizationSSOProvider(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid provider ID"})
		return
	}
	provider, err := h.SSOService.GetProvider(organization.ID, providerID)
	if err != nil {
		writeSSOError(c, err, "Failed to load SSO provider")
		return
	}
	if provider == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "SSO provider not found"})
		return
	}
	if provider.Kind == orgsso.KindSAML {
		result, err := h.SSOService.TestSAMLProvider(organization.ID, providerID)
		if err != nil {
			writeSSOError(c, err, "SAML provider metadata test failed")
			return
		}
		c.JSON(http.StatusOK, dto.SAMLProviderTestResponse{
			EntityID: result.EntityID, SingleSignOnURL: result.SingleSignOnURL,
			SingleLogoutURL: result.SingleLogoutURL, SigningCertificates: result.SigningCertificates,
		})
		return
	}
	result, err := h.SSOService.TestOIDCProvider(c.Request.Context(), organization.ID, providerID)
	if err != nil {
		writeSSOError(c, err, "OIDC provider connection test failed")
		return
	}
	c.JSON(http.StatusOK, dto.OIDCProviderTestResponse{
		Issuer:                result.Issuer,
		AuthorizationEndpoint: result.AuthorizationEndpoint,
		TokenEndpoint:         result.TokenEndpoint,
		JWKSURI:               result.JWKSURI,
		JWKSCount:             result.JWKSCount,
	})
}

// GetOrganizationSSOBranding returns stored and effective SSO branding for an organisation.
// @Summary Get organisation SSO branding
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {object} dto.OrganizationSSOBrandingResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-branding [get]
func (h *Handler) GetOrganizationSSOBranding(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	branding, err := h.SSOService.GetBranding(organization.ID)
	if err != nil {
		writeSSOError(c, err, "Failed to load SSO branding")
		return
	}
	c.JSON(http.StatusOK, ssoBrandingResponse(organization, branding))
}

// UpdateOrganizationSSOBranding validates and replaces the organisation's SSO branding.
// Empty optional fields fall back to the organisation name/deployment theme.
// @Summary Update organisation SSO branding
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.SetOrganizationSSOBrandingRequest true "SSO branding"
// @Success 200 {object} dto.OrganizationSSOBrandingResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-branding [put]
func (h *Handler) UpdateOrganizationSSOBranding(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	var req dto.SetOrganizationSSOBrandingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request body"})
		return
	}
	branding, err := h.SSOService.SetBranding(organization.ID, orgsso.BrandingInput{
		DisplayName:    req.DisplayName,
		LogoURL:        req.LogoURL,
		PrimaryColor:   req.PrimaryColor,
		SecondaryColor: req.SecondaryColor,
	})
	if err != nil {
		writeSSOError(c, err, "Failed to update SSO branding")
		return
	}
	c.JSON(http.StatusOK, ssoBrandingResponse(organization, branding))
}

// DeleteOrganizationSSOBranding removes custom SSO branding and restores the fallback.
// @Summary Delete organisation SSO branding
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/sso-branding [delete]
func (h *Handler) DeleteOrganizationSSOBranding(c *gin.Context) {
	organization, ok := h.ssoOrganization(c)
	if !ok {
		return
	}
	if err := h.SSOService.DeleteBranding(organization.ID); err != nil {
		writeSSOError(c, err, "Failed to delete SSO branding")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Organization SSO branding deleted"})
}
