package admin

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/audit"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

type adminSSOLinkView struct {
	ID               string
	ProviderName     string
	ProviderKind     string
	OrganizationName string
	Subject          string
	Email            string
	Enabled          bool
	LastLoginAt      string
}

type adminSSOProviderOption struct {
	ID               string
	Name             string
	Kind             string
	OrganizationName string
}

func safeAdminRedirect(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/gui" {
		return "/gui/"
	}
	if !strings.HasPrefix(raw, "/gui/") || strings.HasPrefix(raw, "/gui/login") {
		return "/gui/"
	}
	if strings.ContainsAny(raw, "\r\n") ||
		strings.Contains(strings.ToLower(raw), "%0d") ||
		strings.Contains(strings.ToLower(raw), "%0a") {
		return "/gui/"
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Scheme != "" {
		return "/gui/"
	}
	return raw
}

func (h *GUIHandler) renderAdminSSOLogin(
	c *gin.Context,
	status int,
	email string,
	redirect string,
	errorMessage string,
	providers []models.OrganizationSSOProvider,
	branding orgsso.Branding,
) {
	c.Header("Cache-Control", "no-store")
	c.HTML(status, "admin_sso_login", gin.H{
		"Theme":     web.GetTheme(c),
		"Email":     email,
		"Redirect":  redirect,
		"Error":     errorMessage,
		"Providers": providers,
		"Branding":  branding,
	})
}

// AdminSSOLoginPage renders the organization SSO discovery page.
// GET /gui/sso/login
func (h *GUIHandler) AdminSSOLoginPage(c *gin.Context) {
	if h.AdminSSOLogin == nil {
		c.String(http.StatusServiceUnavailable, "Organization SSO is unavailable.")
		return
	}
	errorMessage := ""
	if c.Query("sso_error") != "" {
		errorMessage = "SSO sign-in could not be completed. Please try again."
	}
	h.renderAdminSSOLogin(c, http.StatusOK, "", safeAdminRedirect(c.Query("redirect")), errorMessage, nil, orgsso.Branding{})
}

// AdminSSOLoginDiscover resolves enabled providers for a verified email domain.
// POST /gui/sso/login
func (h *GUIHandler) AdminSSOLoginDiscover(c *gin.Context) {
	if h.AdminSSOLogin == nil {
		c.String(http.StatusServiceUnavailable, "Organization SSO is unavailable.")
		return
	}
	redirect := safeAdminRedirect(c.PostForm("redirect"))
	if _, exists := c.Get(web.RateLimitErrorKey); exists {
		h.renderAdminSSOLogin(c, http.StatusTooManyRequests, "", redirect,
			"Too many sign-in attempts. Please wait and try again.", nil, orgsso.Branding{})
		return
	}
	email := strings.TrimSpace(c.PostForm("email"))
	if email == "" {
		h.renderAdminSSOLogin(c, http.StatusBadRequest, email, redirect, "Email address is required.", nil, orgsso.Branding{})
		return
	}
	providers, err := h.AdminSSOLogin.DiscoverProviders(email)
	if err != nil {
		h.renderAdminSSOLogin(c, http.StatusInternalServerError, email, redirect,
			"SSO sign-in is unavailable. Please try again.", nil, orgsso.Branding{})
		return
	}
	if len(providers) == 0 {
		h.renderAdminSSOLogin(c, http.StatusBadRequest, email, redirect,
			"No organization SSO providers are available for that email address.", nil, orgsso.Branding{})
		return
	}
	branding := orgsso.Branding{}
	if h.AdminSSOLogin.Config != nil {
		if resolved, resolveErr := h.AdminSSOLogin.Config.ResolveBranding(providers[0].OrganizationID); resolveErr == nil {
			branding = resolved
		}
	}
	h.renderAdminSSOLogin(c, http.StatusOK, email, redirect, "", providers, branding)
}

// AdminSSOLoginStart begins an OIDC or SAML login transaction for the selected provider.
// POST /gui/sso/login/:provider_id
func (h *GUIHandler) AdminSSOLoginStart(c *gin.Context) {
	if h.AdminSSOLogin == nil {
		c.String(http.StatusServiceUnavailable, "Organization SSO is unavailable.")
		return
	}
	redirect := safeAdminRedirect(c.PostForm("redirect"))
	if _, exists := c.Get(web.RateLimitErrorKey); exists {
		h.renderAdminSSOLogin(c, http.StatusTooManyRequests, "", redirect,
			"Too many sign-in attempts. Please wait and try again.", nil, orgsso.Branding{})
		return
	}
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		h.renderAdminSSOLogin(c, http.StatusBadRequest, "", redirect, "SSO sign-in could not be started.", nil, orgsso.Branding{})
		return
	}
	result, err := h.AdminSSOLogin.Start(c.Request.Context(), providerID, orgsso.AdminSSOPurposeLogin, "", redirect)
	if orgsso.IsStateUnavailable(err) {
		h.failAdminSSOUnavailable(c, orgsso.AdminSSOPurposeLogin, "admin-sso", "state_store_unavailable")
		return
	}
	if err != nil {
		audit.AdminSSOAction(c, "admin_sso.login_failed", "admin-sso", map[string]interface{}{
			"provider_id": providerID.String(),
			"reason":      "start_rejected",
		})
		h.renderAdminSSOLogin(c, http.StatusBadRequest, "", redirect, "SSO sign-in could not be started.", nil, orgsso.Branding{})
		return
	}
	orgsso.SetAdminSSOStateCookie(c, result.StateNonce)
	c.Redirect(http.StatusFound, result.AuthorizationURL)
}

// AdminSSOLinkStart begins an authenticated explicit link flow for the current admin.
// POST /gui/my-account/sso/link
func (h *GUIHandler) AdminSSOLinkStart(c *gin.Context) {
	if h.AdminSSOLogin == nil || h.SSOService == nil {
		c.Redirect(http.StatusFound, "/gui/my-account?sso_error=1")
		return
	}
	account, err := h.AccountService.Repo.GetByID(c.GetString(web.GUIAdminIDKey))
	if err != nil {
		c.Redirect(http.StatusFound, "/gui/login")
		return
	}
	providerID, err := uuid.Parse(strings.TrimSpace(c.PostForm("provider_id")))
	if err != nil {
		c.Redirect(http.StatusFound, "/gui/my-account?sso_error=1")
		return
	}
	provider, err := h.SSOService.Store.GetProviderByID(providerID)
	if err != nil || provider == nil || !provider.Enabled ||
		(provider.Kind != orgsso.KindOIDC && provider.Kind != orgsso.KindSAML) ||
		!h.adminCanUseProvider(account, provider) {
		c.Redirect(http.StatusFound, "/gui/my-account?sso_error=1")
		return
	}
	result, err := h.AdminSSOLogin.Start(c.Request.Context(), providerID, orgsso.AdminSSOPurposeLink, account.ID.String(), "/gui/my-account")
	if orgsso.IsStateUnavailable(err) {
		h.failAdminSSOUnavailable(c, orgsso.AdminSSOPurposeLink, account.Username, "state_store_unavailable")
		return
	}
	if err != nil {
		c.Redirect(http.StatusFound, "/gui/my-account?sso_error=1")
		return
	}
	orgsso.SetAdminSSOStateCookie(c, result.StateNonce)
	c.Redirect(http.StatusFound, result.AuthorizationURL)
}

// AdminSSOLinkToggle enables or disables one of the current admin's SSO links.
// POST /gui/my-account/sso/links/:id/toggle
func (h *GUIHandler) AdminSSOLinkToggle(c *gin.Context) {
	adminID, err := uuid.Parse(c.GetString(web.GUIAdminIDKey))
	if err != nil {
		c.String(http.StatusUnauthorized, "Admin session is invalid.")
		return
	}
	linkID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.String(http.StatusBadRequest, "Invalid SSO link ID.")
		return
	}
	link, err := h.Repo.GetAdminExternalIdentity(adminID, linkID)
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load SSO link.")
		return
	}
	if link == nil {
		c.String(http.StatusNotFound, "SSO link not found.")
		return
	}
	updated, err := h.Repo.SetAdminExternalIdentityEnabled(adminID, linkID, !link.Enabled)
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to update SSO link.")
		return
	}
	if !updated {
		c.String(http.StatusNotFound, "SSO link not found.")
		return
	}
	c.Redirect(http.StatusFound, "/gui/my-account?sso_link=updated")
}

// AdminSSOLinkDelete removes one of the current admin's SSO links.
// POST /gui/my-account/sso/links/:id/delete
func (h *GUIHandler) AdminSSOLinkDelete(c *gin.Context) {
	adminID, err := uuid.Parse(c.GetString(web.GUIAdminIDKey))
	if err != nil {
		c.String(http.StatusUnauthorized, "Admin session is invalid.")
		return
	}
	linkID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.String(http.StatusBadRequest, "Invalid SSO link ID.")
		return
	}
	deleted, err := h.Repo.DeleteAdminExternalIdentity(adminID, linkID)
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to remove SSO link.")
		return
	}
	if !deleted {
		c.String(http.StatusNotFound, "SSO link not found.")
		return
	}
	c.Redirect(http.StatusFound, "/gui/my-account?sso_link=unlinked")
}

// CompleteAdminOIDC handles the shared OIDC callback when the state belongs to admin SSO.
func (h *GUIHandler) CompleteAdminOIDC(c *gin.Context, state, code, browserNonce string) {
	if h.AdminSSOLogin == nil {
		orgsso.ClearAdminSSOStateCookie(c)
		h.failAdminSSOCallback(c, "", "admin-sso", "sso_unavailable")
		return
	}
	purpose := orgsso.AdminSSOStatePurpose(state)
	identity, err := h.AdminSSOLogin.CompleteOIDC(c.Request.Context(), state, code, browserNonce)
	h.handleAdminSSOIdentity(c, purpose, identity, err)
}

// CompleteAdminSAML handles the shared SAML ACS callback when RelayState belongs to admin SSO.
func (h *GUIHandler) CompleteAdminSAML(c *gin.Context, providerID uuid.UUID, relayState, browserNonce string) {
	if h.AdminSSOLogin == nil {
		orgsso.ClearAdminSSOStateCookie(c)
		h.failAdminSSOCallback(c, orgsso.AdminSSOStatePurpose(relayState), "admin-sso", "sso_unavailable")
		return
	}
	purpose := orgsso.AdminSSOStatePurpose(relayState)
	identity, err := h.AdminSSOLogin.CompleteSAML(c.Request.Context(), providerID, relayState, browserNonce, c.Request)
	h.handleAdminSSOIdentity(c, purpose, identity, err)
}

func (h *GUIHandler) handleAdminSSOIdentity(
	c *gin.Context,
	purpose string,
	identity *orgsso.AdminIdentity,
	err error,
) {
	if orgsso.IsStateUnavailable(err) {
		// Keep the browser binding: state that was not consumed is still valid on retry.
		h.failAdminSSOUnavailable(c, purpose, "admin-sso", "state_store_unavailable")
		return
	}
	orgsso.ClearAdminSSOStateCookie(c)
	if err != nil || identity == nil || identity.Subject == "" {
		h.failAdminSSOCallback(c, purpose, "admin-sso", "callback_rejected")
		return
	}
	if identity.Purpose == orgsso.AdminSSOPurposeLink {
		h.completeAdminSSOLink(c, identity)
		return
	}
	h.completeAdminSSOLogin(c, identity)
}

func (h *GUIHandler) failAdminSSOCallback(c *gin.Context, purpose, actor, reason string) {
	action := "admin_sso.login_failed"
	redirect := "/gui/login?sso_error=1"
	if purpose == orgsso.AdminSSOPurposeLink {
		action = "admin_sso.link_failed"
		redirect = "/gui/my-account?sso_error=1"
	}
	audit.AdminSSOAction(c, action, actor, map[string]interface{}{
		"reason": reason,
	})
	c.Redirect(http.StatusFound, redirect)
}

// failAdminSSOUnavailable refuses an admin SSO request because the shared Redis store could
// not answer. Nothing is accepted from process-local state; the admin can retry.
func (h *GUIHandler) failAdminSSOUnavailable(c *gin.Context, purpose, actor, reason string) {
	action := "admin_sso.login_failed"
	if purpose == orgsso.AdminSSOPurposeLink {
		action = "admin_sso.link_failed"
	}
	audit.AdminSSOAction(c, action, actor, map[string]interface{}{
		"reason": reason,
	})
	c.Header("Retry-After", redis.StateRetryAfterSeconds)
	c.String(http.StatusServiceUnavailable, "Organization SSO is temporarily unavailable. Please try again.")
}

func (h *GUIHandler) completeAdminSSOLink(c *gin.Context, identity *orgsso.AdminIdentity) {
	adminID, err := uuid.Parse(identity.AdminID)
	if err != nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLink, "admin-sso", "invalid_link_transaction")
		return
	}
	account, err := h.AccountService.Repo.GetByID(adminID.String())
	if err != nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLink, "admin-sso", "admin_unavailable")
		return
	}
	if h.SSOService == nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLink, account.Username, "sso_unavailable")
		return
	}
	provider, err := h.SSOService.Store.GetProviderByID(identity.ProviderID)
	if err != nil || provider == nil || !provider.Enabled ||
		(provider.Kind != orgsso.KindOIDC && provider.Kind != orgsso.KindSAML) ||
		!h.adminCanUseProvider(account, provider) {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLink, account.Username, "provider_not_authorized")
		return
	}
	link := &models.AdminExternalIdentity{
		AdminID:    account.ID,
		ProviderID: provider.ID,
		Subject:    identity.Subject,
		Email:      identity.Email,
		Enabled:    true,
	}
	if err := h.Repo.CreateAdminExternalIdentity(link); err != nil {
		reason := "link_failed"
		if isUniqueConstraintError(err) {
			reason = "link_conflict"
		}
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLink, account.Username, reason)
		return
	}
	audit.AdminSSOAction(c, "admin_sso.link", account.Username, map[string]interface{}{
		"link_id":         link.ID.String(),
		"provider_id":     provider.ID.String(),
		"organization_id": provider.OrganizationID.String(),
	})
	c.Redirect(http.StatusFound, "/gui/my-account?sso_link=linked")
}

func (h *GUIHandler) completeAdminSSOLogin(c *gin.Context, identity *orgsso.AdminIdentity) {
	link, err := h.Repo.GetAdminExternalIdentityByProviderSubject(identity.ProviderID, identity.Subject)
	if err != nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, "admin-sso", "link_lookup_failed")
		return
	}
	if link == nil || !link.Enabled {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, "admin-sso", "link_unavailable")
		return
	}
	account, err := h.AccountService.Repo.GetByID(link.AdminID.String())
	if err != nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, "admin-sso", "admin_unavailable")
		return
	}
	if h.SSOService == nil {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, account.Username, "sso_unavailable")
		return
	}
	provider, err := h.SSOService.Store.GetProviderByID(identity.ProviderID)
	if err != nil || provider == nil || !provider.Enabled ||
		(provider.Kind != orgsso.KindOIDC && provider.Kind != orgsso.KindSAML) ||
		!h.adminCanUseProvider(account, provider) {
		h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, account.Username, "provider_or_membership_unavailable")
		return
	}
	redirect := safeAdminRedirect(identity.RedirectTo)
	_ = h.AccountService.Repo.UpdateLastLogin(account.ID.String())
	_ = h.Repo.RecordAdminExternalIdentityLogin(link.ID, identity.Email, time.Now().UTC())
	if account.TwoFAEnabled {
		tempToken, err := h.AccountService.Create2FATempSession(account.ID.String())
		if err != nil {
			h.failAdminSSOUnavailable(c, orgsso.AdminSSOPurposeLogin, account.Username, "twofa_start_failed")
			return
		}
		if err := redis.SetAdmin2FALoginOrigin(tempToken, provider.ID.String()); err != nil {
			_, _ = h.AccountService.Consume2FATempSession(tempToken)
			h.failAdminSSOUnavailable(c, orgsso.AdminSSOPurposeLogin, account.Username, "twofa_start_failed")
			return
		}
		if account.TwoFAMethod == "email" {
			if err := h.AccountService.GenerateAndSendEmail2FACode(account.ID.String()); err != nil {
				_, _ = h.AccountService.Consume2FATempSession(tempToken)
				_ = redis.DeleteAdmin2FALoginOrigin(tempToken)
				h.failAdminSSOCallback(c, orgsso.AdminSSOPurposeLogin, account.Username, "twofa_email_failed")
				return
			}
		}
		redirectURL := "/gui/2fa-verify?token=" + url.QueryEscape(tempToken) + "&method=" + url.QueryEscape(account.TwoFAMethod)
		if redirect != "/gui/" {
			redirectURL += "&redirect=" + url.QueryEscape(redirect)
		}
		c.Redirect(http.StatusFound, redirectURL)
		return
	}
	sessionID, err := h.AccountService.CreateSession(account.ID.String())
	if err != nil {
		h.failAdminSSOUnavailable(c, orgsso.AdminSSOPurposeLogin, account.Username, "session_failed")
		return
	}
	web.SetSessionCookie(c, sessionID, sessionMaxAgeSeconds())
	_ = redis.ClearLoginAttempts(c.ClientIP())
	_ = redis.ClearRateLimitKeys("gui:login", c.ClientIP())
	if web.ClearRateLimitFallback != nil {
		web.ClearRateLimitFallback("gui:login", c.ClientIP())
	}
	audit.AdminSSOAction(c, "admin_sso.login", account.Username, map[string]interface{}{
		"provider_id":     provider.ID.String(),
		"organization_id": provider.OrganizationID.String(),
		"two_fa":          false,
	})
	c.Redirect(http.StatusFound, redirect)
}

func (h *GUIHandler) completeAdminSSOAfter2FA(c *gin.Context, account *models.AdminAccount, tempToken string) (bool, error) {
	providerID, err := redis.GetAdmin2FALoginOrigin(tempToken)
	if err != nil {
		return false, err
	}
	if providerID == "" {
		return false, nil
	}
	_ = redis.DeleteAdmin2FALoginOrigin(tempToken)
	audit.AdminSSOAction(c, "admin_sso.login", account.Username, map[string]interface{}{
		"provider_id": providerID,
		"two_fa":      true,
	})
	return true, nil
}

func (h *GUIHandler) adminCanUseProvider(account *models.AdminAccount, provider *models.OrganizationSSOProvider) bool {
	if account == nil || provider == nil {
		return false
	}
	if account.IsSuperAdmin {
		return true
	}
	membership, err := h.Repo.GetAdminOrgMembership(account.ID, provider.OrganizationID)
	return err == nil && membership != nil
}

func (h *GUIHandler) loadAdminSSOAccountData(
	account *models.AdminAccount,
) ([]adminSSOLinkView, []adminSSOProviderOption) {
	links, err := h.Repo.ListAdminExternalIdentities(account.ID)
	if err != nil {
		links = nil
	}
	linkedProviders := map[uuid.UUID]bool{}
	linkViews := make([]adminSSOLinkView, 0, len(links))
	for _, link := range links {
		linkedProviders[link.ProviderID] = true
		if h.SSOService == nil || h.SSOService.Store == nil {
			continue
		}
		provider, providerErr := h.SSOService.Store.GetProviderByID(link.ProviderID)
		if providerErr != nil || provider == nil {
			continue
		}
		organizationName := ""
		if organization, orgErr := h.Repo.GetOrganizationByID(provider.OrganizationID.String()); orgErr == nil {
			organizationName = organization.Name
		}
		lastLogin := ""
		if link.LastLoginAt != nil {
			lastLogin = link.LastLoginAt.UTC().Format("2006-01-02 15:04")
		}
		linkViews = append(linkViews, adminSSOLinkView{
			ID:               link.ID.String(),
			ProviderName:     provider.Name,
			ProviderKind:     provider.Kind,
			OrganizationName: organizationName,
			Subject:          link.Subject,
			Email:            link.Email,
			Enabled:          link.Enabled,
			LastLoginAt:      lastLogin,
		})
	}
	sort.Slice(linkViews, func(i, j int) bool { return linkViews[i].ProviderName < linkViews[j].ProviderName })

	var organizations []models.Organization
	if account.IsSuperAdmin {
		organizations, _ = h.Repo.ListAllOrganizations()
	} else {
		memberships, membershipErr := h.Repo.ListAdminOrgMemberships(account.ID)
		if membershipErr == nil {
			for _, membership := range memberships {
				organization, orgErr := h.Repo.GetOrganizationByID(membership.OrganizationID.String())
				if orgErr == nil {
					organizations = append(organizations, *organization)
				}
			}
		}
	}
	options := make([]adminSSOProviderOption, 0)
	if h.SSOService != nil {
		for _, organization := range organizations {
			providers, providerErr := h.SSOService.ListProviders(organization.ID)
			if providerErr != nil {
				continue
			}
			for _, provider := range providers {
				if !provider.Enabled || (provider.Kind != orgsso.KindOIDC && provider.Kind != orgsso.KindSAML) ||
					linkedProviders[provider.ID] {
					continue
				}
				options = append(options, adminSSOProviderOption{
					ID:               provider.ID.String(),
					Name:             provider.Name,
					Kind:             provider.Kind,
					OrganizationName: organization.Name,
				})
			}
		}
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].OrganizationName != options[j].OrganizationName {
			return options[i].OrganizationName < options[j].OrganizationName
		}
		return options[i].Name < options[j].Name
	})
	return linkViews, options
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "unique constraint") ||
		strings.Contains(message, "23505")
}
