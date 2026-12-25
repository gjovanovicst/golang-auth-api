package admin

import (
	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// activeOrganizationID returns the organization resolved by the admin organisation
// middleware. It is uuid.Nil when an admin API request carried no X-Organization-ID
// (global super-admin scope).
func activeOrganizationID(c *gin.Context) uuid.UUID {
	if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
		if organizationID, ok := raw.(uuid.UUID); ok {
			return organizationID
		}
	}
	return uuid.Nil
}

// activeOrganizationIDString returns the active organization as a string, or "" for the
// unscoped (global) admin API scope.
func activeOrganizationIDString(c *gin.Context) string {
	organizationID := activeOrganizationID(c)
	if organizationID == uuid.Nil {
		return ""
	}
	return organizationID.String()
}

func activeOrganizationName(c *gin.Context) string {
	if raw, ok := c.Get(web.ActiveOrganizationNameKey); ok {
		if name, ok := raw.(string); ok {
			return name
		}
	}
	return ""
}

// guiActiveOrganizationID returns the active GUI organization, falling back to the
// default organization if the middleware did not run (defensive; every guiAuth route runs
// GUIOrgMiddleware).
func guiActiveOrganizationID(c *gin.Context) string {
	if organizationID := activeOrganizationIDString(c); organizationID != "" {
		return organizationID
	}
	return models.DefaultOrganizationID
}

// tenantInActiveOrganization reports whether a tenant belongs to the active GUI
// organization. Unknown ids and tenants of other organizations both return false so
// callers answer 404.
func (h *GUIHandler) tenantInActiveOrganization(c *gin.Context, tenantID string) bool {
	belongs, err := h.Repo.TenantBelongsToOrganization(tenantID, guiActiveOrganizationID(c))
	return err == nil && belongs
}

// appInActiveOrganization reports whether an application belongs to a tenant of the
// active GUI organization.
func (h *GUIHandler) appInActiveOrganization(c *gin.Context, appID string) bool {
	belongs, err := h.Repo.AppBelongsToOrganization(appID, guiActiveOrganizationID(c))
	return err == nil && belongs
}

// userInActiveOrganization reports whether a user's application belongs to the active
// GUI organization.
func (h *GUIHandler) userInActiveOrganization(c *gin.Context, userID string) bool {
	belongs, err := h.Repo.UserBelongsToOrganization(userID, guiActiveOrganizationID(c))
	return err == nil && belongs
}

// apiKeyInActiveOrganization reports whether an API key is manageable in the active GUI
// organization. App keys must belong to one of its applications; admin keys are global
// (super-admin only until org-bound admin keys land).
func (h *GUIHandler) apiKeyInActiveOrganization(c *gin.Context, apiKey *models.ApiKey) bool {
	if apiKey == nil {
		return false
	}
	if apiKey.AppID == nil {
		return true
	}
	return h.appInActiveOrganization(c, apiKey.AppID.String())
}

// roleInActiveOrganization loads a role and reports whether its application belongs to
// the active GUI organization.
func (h *GUIHandler) roleInActiveOrganization(c *gin.Context, roleID string) (*models.Role, bool) {
	if h.RBACService == nil {
		return nil, false
	}
	role, err := h.RBACService.GetRoleByID(roleID)
	if err != nil {
		return nil, false
	}
	if !h.appInActiveOrganization(c, role.AppID.String()) {
		return nil, false
	}
	return role, true
}

// sessionGroupInActiveOrganization loads a session group and reports whether its tenant
// belongs to the active GUI organization.
func (h *GUIHandler) sessionGroupInActiveOrganization(c *gin.Context, groupID string) (*models.SessionGroup, bool) {
	sessionGroup, err := h.Repo.GetSessionGroupByID(groupID)
	if err != nil {
		return nil, false
	}
	if !h.tenantInActiveOrganization(c, sessionGroup.TenantID.String()) {
		return nil, false
	}
	return sessionGroup, true
}

// emailServerInActiveOrganization reports whether an email server config is manageable in
// the active GUI organization. Global configs (no app) remain super-admin global configs.
func (h *GUIHandler) emailServerInActiveOrganization(c *gin.Context, config *models.EmailServerConfig) bool {
	if config == nil {
		return false
	}
	if config.AppID == nil {
		return true
	}
	return h.appInActiveOrganization(c, config.AppID.String())
}

// emailTemplateInActiveOrganization reports whether an email template is manageable in
// the active GUI organization. Global default templates (no app) remain super-admin.
func (h *GUIHandler) emailTemplateInActiveOrganization(c *gin.Context, tmpl *models.EmailTemplate) bool {
	if tmpl == nil {
		return false
	}
	if tmpl.AppID == nil {
		return true
	}
	return h.appInActiveOrganization(c, tmpl.AppID.String())
}

// emailServerConfigsInActiveOrganization returns the global email server configs plus the
// configs of the active organization's applications.
func (h *GUIHandler) emailServerConfigsInActiveOrganization(c *gin.Context) []models.EmailServerConfig {
	if h.EmailService == nil {
		return nil
	}
	configs, err := h.EmailService.GetAllServerConfigs()
	if err != nil {
		return nil
	}
	scoped := make([]models.EmailServerConfig, 0, len(configs))
	for i := range configs {
		if h.emailServerInActiveOrganization(c, &configs[i]) {
			scoped = append(scoped, configs[i])
		}
	}
	return scoped
}

// emailServerInActiveOrganization is the admin API equivalent.
func (h *Handler) emailServerInActiveOrganization(c *gin.Context, config *models.EmailServerConfig) bool {
	if config == nil {
		return false
	}
	if config.AppID == nil {
		return true
	}
	return h.appInActiveOrganization(c, config.AppID.String())
}

// oauthConfigInActiveOrganization reports whether an OAuth provider config belongs to an
// application of the active GUI organization.
func (h *GUIHandler) oauthConfigInActiveOrganization(c *gin.Context, config *models.OAuthProviderConfig) bool {
	if config == nil {
		return false
	}
	return h.appInActiveOrganization(c, config.AppID.String())
}

// oidcClientInActiveOrganization loads an OIDC client and reports whether its
// application belongs to the active GUI organization.
func (h *GUIHandler) oidcClientInActiveOrganization(c *gin.Context, clientID string) (*models.OIDCClient, bool) {
	if h.OIDCService == nil {
		return nil, false
	}
	id, err := uuid.Parse(clientID)
	if err != nil {
		return nil, false
	}
	client, err := h.OIDCService.GetClient(id)
	if err != nil || client == nil {
		return nil, false
	}
	if !h.appInActiveOrganization(c, client.AppID.String()) {
		return nil, false
	}
	return client, true
}

// webhookEndpointInActiveOrganization reports whether a webhook endpoint belongs to an
// application of the active GUI organization.
func (h *GUIHandler) webhookEndpointInActiveOrganization(c *gin.Context, ep *models.WebhookEndpoint) bool {
	if ep == nil {
		return false
	}
	return h.appInActiveOrganization(c, ep.AppID.String())
}

// endpointInActiveOrganization reports whether a webhook endpoint belongs to the active
// GUI organization.
func (h *GUIHandler) endpointInActiveOrganization(c *gin.Context, endpointID string) bool {
	if h.WebhookService == nil {
		return false
	}
	belongs, err := h.WebhookService.EndpointBelongsToOrganization(endpointID, guiActiveOrganizationID(c))
	return err == nil && belongs
}

// deliveryInActiveOrganization reports whether a webhook delivery belongs to the active
// GUI organization.
func (h *GUIHandler) deliveryInActiveOrganization(c *gin.Context, deliveryID string) bool {
	if h.WebhookService == nil {
		return false
	}
	belongs, err := h.WebhookService.DeliveryBelongsToOrganization(deliveryID, guiActiveOrganizationID(c))
	return err == nil && belongs
}

// emailTemplateInActiveOrganization is the admin API equivalent.
func (h *Handler) emailTemplateInActiveOrganization(c *gin.Context, tmpl *models.EmailTemplate) bool {
	if tmpl == nil {
		return false
	}
	if tmpl.AppID == nil {
		return true
	}
	return h.appInActiveOrganization(c, tmpl.AppID.String())
}

// userInActiveOrganization reports whether a user's application belongs to the active
// admin API organization. Without X-Organization-ID (global super-admin scope) it is true.
func (h *Handler) userInActiveOrganization(c *gin.Context, userID string) bool {
	organizationID := activeOrganizationIDString(c)
	if organizationID == "" {
		return true
	}
	belongs, err := h.Repo.UserBelongsToOrganization(userID, organizationID)
	return err == nil && belongs
}

// appInActiveOrganization reports whether an application belongs to the active admin API
// organization. Without X-Organization-ID (global super-admin scope) it is true.
func (h *Handler) appInActiveOrganization(c *gin.Context, appID string) bool {
	organizationID := activeOrganizationIDString(c)
	if organizationID == "" {
		return true
	}
	belongs, err := h.Repo.AppBelongsToOrganization(appID, organizationID)
	return err == nil && belongs
}
