package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

const ssoGUIFallback = "The SSO operation failed. Please try again."

func (h *GUIHandler) ssoOrganizationID(c *gin.Context) uuid.UUID {
	organizationID, _ := uuid.Parse(guiActiveOrganizationID(c))
	return organizationID
}

func (h *GUIHandler) ssoGUIAllowed(c *gin.Context) bool {
	return h.guiCanManageAdmins(c) && h.SSOService != nil
}

func (h *GUIHandler) ssoGUIRenderForbidden(c *gin.Context) {
	web.PageError(c, http.StatusForbidden, "Only organization owners and super-admins can manage enterprise SSO.")
}

func ssoGUIError(err error, fallback string) string {
	var inputErr *orgsso.InputError
	if errors.As(err, &inputErr) {
		return inputErr.Message
	}
	if errors.Is(err, orgsso.ErrDomainTaken) || errors.Is(err, orgsso.ErrProviderNameTaken) ||
		errors.Is(err, orgsso.ErrDomainNotFound) ||
		errors.Is(err, orgsso.ErrProviderNotFound) || errors.Is(err, orgsso.ErrPolicyNotFound) ||
		errors.Is(err, orgsso.ErrEncryptionDisabled) {
		return err.Error()
	}
	return fallback
}

func splitSSOFormList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// EnterpriseSSOPage renders the organisation-scoped enterprise SSO administration page.
// GET /gui/enterprise-sso
func (h *GUIHandler) EnterpriseSSOPage(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "enterprise-sso",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"ActiveOrgName": activeOrganizationName(c),
		},
	}
	c.HTML(http.StatusOK, "enterprise_sso", data)
}

// SSODomainsPanel renders the domain verification panel.
// GET /gui/sso/domains
func (h *GUIHandler) SSODomainsPanel(c *gin.Context) {
	h.renderSSODomains(c, "", "")
}

func (h *GUIHandler) renderSSODomains(c *gin.Context, success, errMsg string) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	domains, err := h.SSOService.ListDomains(h.ssoOrganizationID(c))
	if err != nil {
		errMsg = "Failed to load domains."
	}
	c.HTML(http.StatusOK, "sso_domains", gin.H{
		"Domains":   domains,
		"Success":   success,
		"Error":     errMsg,
		"CSRFToken": getCSRFToken(c),
	})
}

// SSODomainCreate claims an email domain and returns the updated panel with the DNS challenge.
// POST /gui/sso/domains
func (h *GUIHandler) SSODomainCreate(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	created, err := h.SSOService.CreateDomain(h.ssoOrganizationID(c), c.PostForm("domain"))
	if err != nil {
		h.renderSSODomains(c, "", ssoGUIError(err, "Failed to claim domain."))
		return
	}
	h.renderSSODomains(c, fmt.Sprintf("Claimed %s. Publish the TXT record below, then click Verify.", created.Domain), "")
}

// SSODomainVerify checks the DNS TXT challenge for a claimed domain.
// POST /gui/sso/domains/:domain_id/verify
func (h *GUIHandler) SSODomainVerify(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	domainID, err := uuid.Parse(c.Param("domain_id"))
	if err != nil {
		h.renderSSODomains(c, "", "Invalid domain ID.")
		return
	}
	record, err := h.SSOService.VerifyDomain(c.Request.Context(), h.ssoOrganizationID(c), domainID)
	if err != nil {
		h.renderSSODomains(c, "", ssoGUIError(err, "Domain verification failed. Check the TXT record and DNS propagation."))
		return
	}
	h.renderSSODomains(c, fmt.Sprintf("Verified %s.", record.Domain), "")
}

// SSODomainDelete removes a claimed domain.
// DELETE /gui/sso/domains/:domain_id
func (h *GUIHandler) SSODomainDelete(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	domainID, err := uuid.Parse(c.Param("domain_id"))
	if err != nil {
		h.renderSSODomains(c, "", "Invalid domain ID.")
		return
	}
	if err := h.SSOService.DeleteDomain(h.ssoOrganizationID(c), domainID); err != nil {
		h.renderSSODomains(c, "", ssoGUIError(err, "Failed to delete domain."))
		return
	}
	h.renderSSODomains(c, "Domain deleted.", "")
}

// SSOProvidersPanel renders the provider list and actions.
// GET /gui/sso/providers
func (h *GUIHandler) SSOProvidersPanel(c *gin.Context) {
	h.renderSSOProviders(c, "", "")
}

func (h *GUIHandler) renderSSOProviders(c *gin.Context, success, errMsg string) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providers, err := h.SSOService.ListProviders(h.ssoOrganizationID(c))
	if err != nil {
		errMsg = "Failed to load SSO providers."
	}
	responses := make([]dto.OrganizationSSOProviderResponse, 0, len(providers))
	for _, provider := range providers {
		responses = append(responses, ssoProviderResponse(provider, h.SSOService))
	}
	c.HTML(http.StatusOK, "sso_providers", gin.H{
		"Providers": responses,
		"Success":   success,
		"Error":     errMsg,
		"CSRFToken": getCSRFToken(c),
	})
}

type ssoOIDCFormData struct {
	Provider       dto.OrganizationSSOProviderResponse
	AllowedDomains string
	Scopes         string
	IsEdit         bool
	CSRFToken      string
}

type ssoSAMLFormData struct {
	Provider       dto.OrganizationSSOProviderResponse
	AllowedDomains string
	NameIDFormat   string
	IsEdit         bool
	CSRFToken      string
}

func (h *GUIHandler) SSOOIDCProviderForm(c *gin.Context) {
	h.renderSSOOIDCForm(c, dto.OrganizationSSOProviderResponse{
		Enabled: false, JITEnabled: false, OIDCScopes: []string{"openid", "profile", "email"},
		OIDCEmailClaim: "email", AllowedEmailDomains: h.ssoVerifiedDomains(c),
		OIDCRedirectURI: h.SSOService.OIDCRedirectURI(),
	}, false)
}

func (h *GUIHandler) SSOSAMLProviderForm(c *gin.Context) {
	h.renderSSOSAMLForm(c, dto.OrganizationSSOProviderResponse{
		AllowedEmailDomains: h.ssoVerifiedDomains(c),
	}, false)
}

func (h *GUIHandler) ssoVerifiedDomains(c *gin.Context) []string {
	domains, err := h.SSOService.Store.VerifiedDomains(h.ssoOrganizationID(c))
	if err != nil {
		return nil
	}
	return domains
}

func (h *GUIHandler) SSOProviderEditForm(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Invalid provider ID.</div>`)
		return
	}
	provider, err := h.SSOService.GetProvider(h.ssoOrganizationID(c), providerID)
	if err != nil || provider == nil {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">SSO provider not found.</div>`)
		return
	}
	response := ssoProviderResponse(*provider, h.SSOService)
	if provider.Kind == orgsso.KindSAML {
		h.renderSSOSAMLForm(c, response, true)
		return
	}
	h.renderSSOOIDCForm(c, response, true)
}

func (h *GUIHandler) renderSSOOIDCForm(c *gin.Context, provider dto.OrganizationSSOProviderResponse, isEdit bool) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	c.HTML(http.StatusOK, "sso_provider_oidc_form", ssoOIDCFormData{
		Provider:       provider,
		AllowedDomains: strings.Join(provider.AllowedEmailDomains, ", "),
		Scopes:         strings.Join(provider.OIDCScopes, ", "),
		IsEdit:         isEdit,
		CSRFToken:      getCSRFToken(c),
	})
}

func (h *GUIHandler) renderSSOSAMLForm(c *gin.Context, provider dto.OrganizationSSOProviderResponse, isEdit bool) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	nameIDFormat := provider.SAMLNameIDFormat
	if strings.TrimSpace(nameIDFormat) == "" {
		nameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	}
	c.HTML(http.StatusOK, "sso_provider_saml_form", ssoSAMLFormData{
		Provider:       provider,
		AllowedDomains: strings.Join(provider.AllowedEmailDomains, ", "),
		NameIDFormat:   nameIDFormat,
		IsEdit:         isEdit,
		CSRFToken:      getCSRFToken(c),
	})
}

// SSOProviderCreateOIDC creates an OIDC provider from the GUI form.
// POST /gui/sso/providers
func (h *GUIHandler) SSOProviderCreateOIDC(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	input, err := oidcInputFromRequest(dto.CreateOIDCProviderRequest{
		Name: c.PostForm("name"), Enabled: c.PostForm("enabled") == "on",
		JITEnabled: c.PostForm("jit_enabled") == "on", DefaultTeamID: c.PostForm("default_team_id"),
		AllowedEmailDomains: splitSSOFormList(c.PostForm("allowed_email_domains")),
		Issuer:              c.PostForm("issuer"), DiscoveryURL: c.PostForm("discovery_url"),
		ClientID: c.PostForm("client_id"), ClientSecret: c.PostForm("client_secret"),
		Scopes: splitSSOFormList(c.PostForm("scopes")), EmailClaim: c.PostForm("email_claim"),
		GroupsClaim: c.PostForm("groups_claim"),
	})
	if err != nil {
		h.renderSSOProviders(c, "", err.Error())
		return
	}
	if _, err := h.SSOService.CreateOIDCProvider(c.Request.Context(), h.ssoOrganizationID(c), input); err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "Failed to create OIDC provider."))
		return
	}
	c.Header("HX-Trigger", "ssoProviderSaved")
	h.renderSSOProviders(c, "OIDC provider created. Register the redirect URI at the IdP, then enable/test it.", "")
}

// SSOProviderCreateSAML creates a SAML provider from the GUI form.
// POST /gui/sso/providers/saml
func (h *GUIHandler) SSOProviderCreateSAML(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	input, err := samlInputFromRequest(dto.CreateSAMLProviderRequest{
		Name: c.PostForm("name"), Enabled: c.PostForm("enabled") == "on",
		JITEnabled: c.PostForm("jit_enabled") == "on", DefaultTeamID: c.PostForm("default_team_id"),
		AllowedEmailDomains: splitSSOFormList(c.PostForm("allowed_email_domains")),
		MetadataXML:         c.PostForm("idp_metadata_xml"), NameIDFormat: c.PostForm("name_id_format"),
	})
	if err != nil {
		h.renderSSOProviders(c, "", err.Error())
		return
	}
	if _, err := h.SSOService.CreateSAMLProvider(h.ssoOrganizationID(c), input); err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "Failed to create SAML provider."))
		return
	}
	c.Header("HX-Trigger", "ssoProviderSaved")
	h.renderSSOProviders(c, "SAML provider created. Give the IdP the SP metadata/ACS URLs shown below.", "")
}

// SSOProviderUpdateOIDC updates an OIDC provider from the GUI form.
// PUT /gui/sso/providers/:provider_id
func (h *GUIHandler) SSOProviderUpdateOIDC(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		h.renderSSOProviders(c, "", "Invalid provider ID.")
		return
	}
	input, err := oidcInputFromUpdateRequest(dto.UpdateOIDCProviderRequest{
		Name: c.PostForm("name"), Enabled: c.PostForm("enabled") == "on",
		JITEnabled: c.PostForm("jit_enabled") == "on", DefaultTeamID: c.PostForm("default_team_id"),
		AllowedEmailDomains: splitSSOFormList(c.PostForm("allowed_email_domains")),
		Issuer:              c.PostForm("issuer"), DiscoveryURL: c.PostForm("discovery_url"),
		ClientID: c.PostForm("client_id"), ClientSecret: c.PostForm("client_secret"),
		Scopes: splitSSOFormList(c.PostForm("scopes")), EmailClaim: c.PostForm("email_claim"),
		GroupsClaim: c.PostForm("groups_claim"),
	})
	if err != nil {
		h.renderSSOProviders(c, "", err.Error())
		return
	}
	if _, err := h.SSOService.UpdateOIDCProvider(c.Request.Context(), h.ssoOrganizationID(c), providerID, input); err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "Failed to update OIDC provider."))
		return
	}
	c.Header("HX-Trigger", "ssoProviderSaved")
	h.renderSSOProviders(c, "OIDC provider updated. Leave the secret empty on future edits to keep it.", "")
}

// SSOProviderUpdateSAML updates a SAML provider from the GUI form.
// PUT /gui/sso/providers/:provider_id/saml
func (h *GUIHandler) SSOProviderUpdateSAML(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		h.renderSSOProviders(c, "", "Invalid provider ID.")
		return
	}
	input, err := samlInputFromUpdateRequest(dto.UpdateSAMLProviderRequest{
		Name: c.PostForm("name"), Enabled: c.PostForm("enabled") == "on",
		JITEnabled: c.PostForm("jit_enabled") == "on", DefaultTeamID: c.PostForm("default_team_id"),
		AllowedEmailDomains: splitSSOFormList(c.PostForm("allowed_email_domains")),
		MetadataXML:         c.PostForm("idp_metadata_xml"), NameIDFormat: c.PostForm("name_id_format"),
	})
	if err != nil {
		h.renderSSOProviders(c, "", err.Error())
		return
	}
	if _, err := h.SSOService.UpdateSAMLProvider(h.ssoOrganizationID(c), providerID, input); err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "Failed to update SAML provider."))
		return
	}
	c.Header("HX-Trigger", "ssoProviderSaved")
	h.renderSSOProviders(c, "SAML provider updated. Leave metadata empty to keep the stored document.", "")
}

// SSOProviderTest runs the appropriate provider connectivity/metadata test.
// POST /gui/sso/providers/:provider_id/test
func (h *GUIHandler) SSOProviderTest(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		h.renderSSOProviders(c, "", "Invalid provider ID.")
		return
	}
	provider, err := h.SSOService.GetProvider(h.ssoOrganizationID(c), providerID)
	if err != nil || provider == nil {
		h.renderSSOProviders(c, "", "SSO provider not found.")
		return
	}
	if provider.Kind == orgsso.KindSAML {
		result, err := h.SSOService.TestSAMLProvider(h.ssoOrganizationID(c), providerID)
		if err != nil {
			h.renderSSOProviders(c, "", ssoGUIError(err, "SAML provider metadata test failed."))
			return
		}
		h.renderSSOProviders(c, fmt.Sprintf("SAML metadata valid: %s (%d signing certificate(s)).", result.EntityID, result.SigningCertificates), "")
		return
	}
	result, err := h.SSOService.TestOIDCProvider(c.Request.Context(), h.ssoOrganizationID(c), providerID)
	if err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "OIDC provider connection test failed."))
		return
	}
	h.renderSSOProviders(c, fmt.Sprintf("OIDC discovery/JWKS test passed: %s (%d key(s)).", result.Issuer, result.JWKSCount), "")
}

// SSOProviderDelete removes a provider from the active organisation.
// DELETE /gui/sso/providers/:provider_id
func (h *GUIHandler) SSOProviderDelete(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		h.renderSSOProviders(c, "", "Invalid provider ID.")
		return
	}
	if err := h.SSOService.DeleteProvider(h.ssoOrganizationID(c), providerID); err != nil {
		h.renderSSOProviders(c, "", ssoGUIError(err, "Failed to delete SSO provider."))
		return
	}
	h.renderSSOProviders(c, "SSO provider deleted.", "")
}

type guiSSOPolicyView struct {
	ID        string
	AppID     string
	Scope     string
	Mode      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SSOPolicyPanel renders the org/app policy editor and list.
// GET /gui/sso/policy
func (h *GUIHandler) SSOPolicyPanel(c *gin.Context) {
	h.renderSSOPolicy(c, "", "")
}

func (h *GUIHandler) renderSSOPolicy(c *gin.Context, success, errMsg string) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	organizationID := h.ssoOrganizationID(c)
	policies, err := h.SSOService.ListPolicies(organizationID)
	if err != nil {
		errMsg = "Failed to load SSO policies."
	}
	apps, appErr := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	if appErr != nil {
		apps = nil
	}
	appNames := make(map[uuid.UUID]string, len(apps))
	for _, app := range apps {
		appNames[app.ID] = app.Name
	}
	views := make([]guiSSOPolicyView, 0, len(policies))
	for _, policy := range policies {
		view := guiSSOPolicyView{
			ID: policy.ID.String(), Mode: policy.Mode, CreatedAt: policy.CreatedAt, UpdatedAt: policy.UpdatedAt,
			Scope: "Organization default",
		}
		if policy.AppID != nil {
			view.AppID = policy.AppID.String()
			view.Scope = "Application override"
			if name := appNames[*policy.AppID]; name != "" {
				view.Scope = "Application: " + name
			}
		}
		views = append(views, view)
	}
	c.HTML(http.StatusOK, "sso_policy", gin.H{
		"Policies":  views,
		"Apps":      apps,
		"Success":   success,
		"Error":     errMsg,
		"CSRFToken": getCSRFToken(c),
	})
}

// SSOPolicySet upserts the org default or app override from the GUI form.
// PUT /gui/sso/policy
func (h *GUIHandler) SSOPolicySet(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	var appID *uuid.UUID
	if value := strings.TrimSpace(c.PostForm("app_id")); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			h.renderSSOPolicy(c, "", "Invalid application.")
			return
		}
		appID = &parsed
	}
	policy, err := h.SSOService.SetPolicy(h.ssoOrganizationID(c), appID, c.PostForm("mode"))
	if err != nil {
		h.renderSSOPolicy(c, "", ssoGUIError(err, "Failed to set SSO policy."))
		return
	}
	h.renderSSOPolicy(c, fmt.Sprintf("SSO policy saved (%s).", policy.Mode), "")
}

// SSOPolicyDelete removes an org/app policy row.
// DELETE /gui/sso/policy/:policy_id
func (h *GUIHandler) SSOPolicyDelete(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	policyID, err := uuid.Parse(c.Param("policy_id"))
	if err != nil {
		h.renderSSOPolicy(c, "", "Invalid policy ID.")
		return
	}
	if err := h.SSOService.DeletePolicy(h.ssoOrganizationID(c), policyID); err != nil {
		h.renderSSOPolicy(c, "", ssoGUIError(err, "Failed to delete SSO policy."))
		return
	}
	h.renderSSOPolicy(c, "SSO policy deleted.", "")
}

// SSOBrandingPanel renders the organisation SSO branding form and current fallback.
// GET /gui/sso/branding
func (h *GUIHandler) SSOBrandingPanel(c *gin.Context) {
	h.renderSSOBranding(c, "", "")
}

func (h *GUIHandler) renderSSOBranding(c *gin.Context, success, errMsg string) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	organizationID := h.ssoOrganizationID(c)
	branding, err := h.SSOService.GetBranding(organizationID)
	if err != nil {
		errMsg = "Failed to load SSO branding."
	}
	organization := &models.Organization{ID: organizationID, Name: activeOrganizationName(c)}
	c.HTML(http.StatusOK, "sso_branding", gin.H{
		"Branding":  ssoBrandingResponse(organization, branding),
		"Success":   success,
		"Error":     errMsg,
		"CSRFToken": getCSRFToken(c),
	})
}

// SSOBrandingSave validates and stores the organisation's SSO branding.
// PUT /gui/sso/branding
func (h *GUIHandler) SSOBrandingSave(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	if _, err := h.SSOService.SetBranding(h.ssoOrganizationID(c), orgsso.BrandingInput{
		DisplayName:    c.PostForm("display_name"),
		LogoURL:        c.PostForm("logo_url"),
		PrimaryColor:   c.PostForm("primary_color"),
		SecondaryColor: c.PostForm("secondary_color"),
	}); err != nil {
		h.renderSSOBranding(c, "", ssoGUIError(err, "Failed to save SSO branding."))
		return
	}
	h.renderSSOBranding(c, "SSO branding saved.", "")
}

// SSOBrandingDelete removes custom SSO branding and restores the fallback.
// DELETE /gui/sso/branding
func (h *GUIHandler) SSOBrandingDelete(c *gin.Context) {
	if !h.ssoGUIAllowed(c) {
		h.ssoGUIRenderForbidden(c)
		return
	}
	if err := h.SSOService.DeleteBranding(h.ssoOrganizationID(c)); err != nil {
		h.renderSSOBranding(c, "", ssoGUIError(err, "Failed to remove SSO branding."))
		return
	}
	h.renderSSOBranding(c, "SSO branding removed. The organisation name and deployment theme apply.", "")
}
