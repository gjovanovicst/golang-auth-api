package admin

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/samlidp"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type samlIdPPageData struct {
	Apps      []AppWithTenant
	AppID     string
	AppName   string
	Config    dto.SAMLIdPConfigResponse
	Providers []dto.SAMLServiceProviderResponse
	EditingID string
	Form      samlServiceProviderForm
	Success   string
	Error     string
}

type samlServiceProviderForm struct {
	Name             string
	EntityID         string
	ACSURL           string
	SLOURL           string
	NameIDFormat     string
	AttributeMapping string
	MetadataXML      string
	Enabled          bool
}

func defaultSAMLProviderForm() samlServiceProviderForm {
	return samlServiceProviderForm{
		NameIDFormat:     samlidp.NameIDPersistent,
		AttributeMapping: "{\n  \"email\": \"email\",\n  \"givenName\": \"givenName\",\n  \"familyName\": \"familyName\",\n  \"name\": \"name\"\n}",
		Enabled:          true,
	}
}

func samlGUIError(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	message := err.Error()
	for _, prefix := range []string{"saml idp: validation: ", "saml idp: "} {
		if strings.HasPrefix(message, prefix) {
			message = strings.TrimPrefix(message, prefix)
			break
		}
	}
	if message == "" {
		return fallback
	}
	return message
}

func (h *GUIHandler) samlApp(c *gin.Context, appID string) (*models.Application, bool) {
	if appID == "" || !h.appInActiveOrganization(c, appID) {
		return nil, false
	}
	app, err := h.Repo.GetAppByID(appID)
	if err != nil {
		return nil, false
	}
	return app, true
}

func samlConfigView(service *samlidp.Service, appID uuid.UUID, config *models.SAMLIdPConfig) dto.SAMLIdPConfigResponse {
	response := dto.SAMLIdPConfigResponse{
		ApplicationID: appID.String(),
		EntityID:      service.EffectiveEntityID(config, appID),
		MetadataURL:   service.MetadataURL(appID),
		SSOURL:        service.SSOURL(appID),
		SLOURL:        service.SLOURL(appID),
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

func samlSPView(provider models.SAMLServiceProvider) dto.SAMLServiceProviderResponse {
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

func (h *GUIHandler) renderSAMLIdPPage(c *gin.Context, appID, spID, success, errMsg string) {
	if h.SAMLService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">SAML IdP service unavailable</div>`)
		return
	}
	var (
		apps []AppWithTenant
		err  error
	)
	if h.Repo != nil {
		apps, err = h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
		if err != nil {
			apps = nil
		}
	}
	data := samlIdPPageData{
		Apps:    apps,
		AppID:   appID,
		Success: success,
		Error:   errMsg,
		Form:    defaultSAMLProviderForm(),
	}
	if appID != "" {
		app, ok := h.samlApp(c, appID)
		if !ok {
			data.Error = "Application not found."
		} else {
			data.AppName = app.Name
			config, cfgErr := h.SAMLService.GetConfig(c.Request.Context(), app.ID)
			if cfgErr != nil {
				data.Error = samlGUIError(cfgErr, "Failed to load SAML IdP configuration.")
			} else {
				data.Config = samlConfigView(h.SAMLService, app.ID, config)
			}
			providers, listErr := h.SAMLService.ListServiceProviders(c.Request.Context(), app.ID)
			if listErr != nil {
				if data.Error == "" {
					data.Error = samlGUIError(listErr, "Failed to load SAML service providers.")
				}
			} else {
				for _, provider := range providers {
					data.Providers = append(data.Providers, samlSPView(provider))
				}
			}
			if spID != "" {
				providerID, parseErr := uuid.Parse(spID)
				if parseErr != nil {
					data.Error = "Invalid service-provider ID."
				} else if provider, getErr := h.SAMLService.GetServiceProvider(c.Request.Context(), app.ID, providerID); getErr != nil {
					data.Error = samlGUIError(getErr, "SAML service provider not found.")
				} else {
					data.EditingID = provider.ID.String()
					mappingText := ""
					if len(provider.AttributeMapping) > 0 {
						if pretty, marshalErr := json.MarshalIndent(json.RawMessage(provider.AttributeMapping), "", "  "); marshalErr == nil {
							mappingText = string(pretty)
						}
					}
					if strings.TrimSpace(mappingText) == "" {
						pretty, _ := json.MarshalIndent(defaultSAMLProviderFormAttributeMap(), "", "  ")
						mappingText = string(pretty)
					}
					data.Form = samlServiceProviderForm{
						Name:             provider.Name,
						EntityID:         provider.EntityID,
						ACSURL:           provider.ACSURL,
						SLOURL:           provider.SLOURL,
						NameIDFormat:     provider.NameIDFormat,
						AttributeMapping: mappingText,
						MetadataXML:      provider.MetadataXML,
						Enabled:          provider.Enabled,
					}
				}
			}
		}
	}
	theme := web.GetTheme(c)
	c.HTML(http.StatusOK, "saml_idp", web.TemplateData{
		ActivePage:    "saml-idp",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Theme:         theme,
		Data:          data,
	})
}

func defaultSAMLProviderFormAttributeMap() map[string]string {
	return map[string]string{
		"email":      "email",
		"givenName":  "givenName",
		"familyName": "familyName",
		"name":       "name",
	}
}

func (h *GUIHandler) requireSAMLService(c *gin.Context) bool {
	if h.SAMLService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">SAML IdP service unavailable</div>`)
		return false
	}
	return true
}

// SAMLIdPPage renders the SAML IdP configuration page.
// GET /gui/saml-idp
func (h *GUIHandler) SAMLIdPPage(c *gin.Context) {
	h.renderSAMLIdPPage(c, c.Query("app_id"), c.Query("sp_id"), "", "")
}

// SAMLIdPConfigSave enables/disables the app SAML IdP and updates its optional entity ID.
// POST /gui/saml-idp/config
func (h *GUIHandler) SAMLIdPConfigSave(c *gin.Context) {
	if !h.requireSAMLService(c) {
		return
	}
	appID := strings.TrimSpace(c.PostForm("app_id"))
	app, ok := h.samlApp(c, appID)
	if !ok {
		h.renderSAMLIdPPage(c, appID, "", "", "Application not found.")
		return
	}
	enabled := c.PostForm("enabled") == "on"
	entityID := strings.TrimSpace(c.PostForm("entity_id"))
	if _, err := h.SAMLService.UpdateConfig(c.Request.Context(), app.ID, enabled, entityID); err != nil {
		h.renderSAMLIdPPage(c, app.ID.String(), "", "", samlGUIError(err, "Failed to save SAML IdP configuration."))
		return
	}
	h.renderSAMLIdPPage(c, app.ID.String(), "", "SAML IdP configuration saved.", "")
}

// SAMLIdPRotateKey rotates the app SAML signing key.
// POST /gui/saml-idp/rotate-key
func (h *GUIHandler) SAMLIdPRotateKey(c *gin.Context) {
	if !h.requireSAMLService(c) {
		return
	}
	appID := strings.TrimSpace(c.PostForm("app_id"))
	app, ok := h.samlApp(c, appID)
	if !ok {
		h.renderSAMLIdPPage(c, appID, "", "", "Application not found.")
		return
	}
	if _, err := h.SAMLService.RotateKey(c.Request.Context(), app.ID); err != nil {
		h.renderSAMLIdPPage(c, app.ID.String(), "", "", samlGUIError(err, "Failed to rotate SAML signing key."))
		return
	}
	h.renderSAMLIdPPage(c, app.ID.String(), "", "SAML signing key rotated. The previous certificate remains in metadata for the overlap window.", "")
}

// SAMLServiceProviderSave creates or updates an SP registration.
// POST /gui/saml-idp/service-providers
func (h *GUIHandler) SAMLServiceProviderSave(c *gin.Context) {
	if !h.requireSAMLService(c) {
		return
	}
	appID := strings.TrimSpace(c.PostForm("app_id"))
	app, ok := h.samlApp(c, appID)
	if !ok {
		h.renderSAMLIdPPage(c, appID, "", "", "Application not found.")
		return
	}
	spID := strings.TrimSpace(c.PostForm("sp_id"))
	mapping := map[string]string{}
	if raw := strings.TrimSpace(c.PostForm("attribute_mapping")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
			h.renderSAMLIdPPage(c, app.ID.String(), spID, "", "Attribute mapping must be a JSON object of string values.")
			return
		}
	}
	enabled := c.PostForm("enabled") == "on"
	input := samlidp.ServiceProviderInput{
		Name:             strings.TrimSpace(c.PostForm("name")),
		EntityID:         strings.TrimSpace(c.PostForm("entity_id")),
		ACSURL:           strings.TrimSpace(c.PostForm("acs_url")),
		SLOURL:           strings.TrimSpace(c.PostForm("slo_url")),
		NameIDFormat:     strings.TrimSpace(c.PostForm("name_id_format")),
		AttributeMapping: mapping,
		Enabled:          &enabled,
		MetadataXML:      strings.TrimSpace(c.PostForm("metadata_xml")),
	}
	var err error
	if spID == "" {
		_, err = h.SAMLService.CreateServiceProvider(c.Request.Context(), app.ID, input)
	} else {
		providerID, parseErr := uuid.Parse(spID)
		if parseErr != nil {
			h.renderSAMLIdPPage(c, app.ID.String(), spID, "", "Invalid service-provider ID.")
			return
		}
		_, err = h.SAMLService.UpdateServiceProvider(c.Request.Context(), app.ID, providerID, input)
	}
	if err != nil {
		h.renderSAMLIdPPage(c, app.ID.String(), spID, "", samlGUIError(err, "Failed to save SAML service provider."))
		return
	}
	h.renderSAMLIdPPage(c, app.ID.String(), "", "SAML service provider saved.", "")
}

// SAMLServiceProviderDelete removes one SP registration.
// POST /gui/saml-idp/service-providers/:sp_id/delete
func (h *GUIHandler) SAMLServiceProviderDelete(c *gin.Context) {
	if !h.requireSAMLService(c) {
		return
	}
	appID := strings.TrimSpace(c.PostForm("app_id"))
	app, ok := h.samlApp(c, appID)
	if !ok {
		h.renderSAMLIdPPage(c, appID, "", "", "Application not found.")
		return
	}
	providerID, err := uuid.Parse(c.Param("sp_id"))
	if err != nil {
		h.renderSAMLIdPPage(c, app.ID.String(), "", "", "Invalid service-provider ID.")
		return
	}
	if err := h.SAMLService.DeleteServiceProvider(c.Request.Context(), app.ID, providerID); err != nil {
		h.renderSAMLIdPPage(c, app.ID.String(), "", "", samlGUIError(err, "Failed to delete SAML service provider."))
		return
	}
	h.renderSAMLIdPPage(c, app.ID.String(), "", "SAML service provider deleted.", "")
}
