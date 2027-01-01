package orgsso

import (
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/util"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/google/uuid"
)

const orgSSOStateCookieName = "org_sso_state_nonce"

// Handler exposes the public, browser-facing OIDC login endpoints. Provider configuration
// remains on the authenticated admin API.
type Handler struct {
	Login *LoginService
	// AdminSSO completes admin GUI SSO callbacks that arrive on the shared organisation
	// provider callback URLs (OIDC redirect URI and SAML ACS). It is optional so the
	// existing app-user SSO flow remains usable on its own.
	AdminSSO AdminSSOCallback
}

// AdminSSOCallback adapts the shared OIDC/SAML callback routes to the admin GUI SSO flow.
type AdminSSOCallback interface {
	CompleteAdminOIDC(c *gin.Context, state, code, browserNonce string)
	CompleteAdminSAML(c *gin.Context, providerID uuid.UUID, relayState, browserNonce string)
}

// NewHandler constructs the public SSO handler.
func NewHandler(login *LoginService) *Handler {
	return &Handler{Login: login}
}

// Providers lists enabled providers for the app's organisation. It deliberately returns only
// id/name/kind so the login page learns nothing about issuer/client/secret configuration.
// The resolved organisation branding is included for safe SSO login rendering.
// @Summary List enabled SSO providers for an application
// @Tags SSO
// @Produce json
// @Param app_id path string true "Application ID"
// @Success 200 {object} dto.PublicSSOProvidersResponse
// @Failure 404 {object} map[string]string
// @Router /auth/sso/{app_id}/providers [get]
func (h *Handler) Providers(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid application ID"})
		return
	}
	if h.Login == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SSO is not configured"})
		return
	}
	providers, err := h.Login.Providers(appID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "SSO is not available for this application"})
		return
	}
	response := make([]dto.PublicSSOProviderResponse, 0, len(providers))
	for _, provider := range providers {
		response = append(response, dto.PublicSSOProviderResponse{
			ID: provider.ID.String(), Name: provider.Name, Kind: provider.Kind,
		})
	}
	ssoRequired, err := h.Login.Config.SSORequiredForApp(appID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "SSO policy is not available"})
		return
	}
	branding, err := h.Login.BrandingForApp(appID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "SSO branding is not available"})
		return
	}
	c.JSON(http.StatusOK, dto.PublicSSOProvidersResponse{
		Providers:   response,
		SSORequired: ssoRequired,
		Branding: dto.PublicSSOBrandingResponse{
			DisplayName:    branding.DisplayName,
			LogoURL:        branding.LogoURL,
			PrimaryColor:   branding.PrimaryColor,
			SecondaryColor: branding.SecondaryColor,
		},
	})
}

// SAMLMetadata returns the provider-specific SP metadata document for an IdP setup.
// @Summary SAML SP metadata
// @Tags SSO
// @Produce application/samlmetadata+xml
// @Param provider_id path string true "SAML provider ID"
// @Success 200 {string} string "SAML SP metadata XML"
// @Failure 404 {object} map[string]string
// @Router /auth/sso/saml/metadata/{provider_id} [get]
func (h *Handler) SAMLMetadata(c *gin.Context) {
	providerID, err := uuid.Parse(c.Param("provider_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SAML provider ID"})
		return
	}
	if h.Login == nil || h.Login.Config == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SAML is not configured"})
		return
	}
	metadata, err := h.Login.Config.ProviderMetadataXML(providerID)
	if err != nil {
		if errors.Is(err, ErrProviderNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "SAML provider not found"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "SAML metadata is not available"})
		return
	}
	c.Data(http.StatusOK, "application/samlmetadata+xml; charset=utf-8", []byte(metadata))
}

// SAMLACS handles the IdP's HTTP-POST SAML response.
// @Summary Organisation SAML ACS
// @Tags SSO
// @Accept x-www-form-urlencoded
// @Produce json
// @Param provider_id path string true "SAML provider ID"
// @Success 302 "Redirect to the frontend with sso_code"
// @Failure 400 {object} map[string]string
// @Failure 503 {object} map[string]string "Shared state store unavailable; retry after Retry-After"
// @Router /auth/sso/saml/{provider_id}/acs [post]
func (h *Handler) SAMLACS(c *gin.Context) {
	providerUUID, parseErr := uuid.Parse(c.Param("provider_id"))
	if parseErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SAML provider ID"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if err := c.Request.ParseForm(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SAML response"})
		return
	}
	relayState := c.PostForm("RelayState")
	if h.AdminSSO != nil && IsAdminSSOState(relayState) {
		browserNonce, _ := c.Cookie(AdminSSOStateCookieName)
		h.AdminSSO.CompleteAdminSAML(c, providerUUID, relayState, browserNonce)
		return
	}
	if h.Login == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SAML is not configured"})
		return
	}
	browserNonce, _ := c.Cookie(orgSSOStateCookieName)
	result, err := h.Login.CompleteSAML(c.Request.Context(), providerUUID,
		relayState, browserNonce, c.Request)
	if IsStateUnavailable(err) {
		respondStateUnavailable(c)
		return
	}
	if err != nil {
		log.Printf("[sso] SAML ACS rejected: %v", err)
		clearOrgSSOStateCookie(c)
		c.JSON(http.StatusBadRequest, gin.H{"error": "SAML login was not completed"})
		return
	}
	c.Redirect(http.StatusFound, result.RedirectURL)
}

// Start begins an OIDC or SAML SP login and redirects the browser to the upstream IdP.
// @Summary Start organisation SSO login
// @Tags SSO
// @Produce json
// @Param app_id path string true "Application ID"
// @Param provider_id path string true "SSO provider ID"
// @Param redirect_uri query string false "Allow-listed frontend callback URL"
// @Success 302 "Redirect to the upstream identity provider"
// @Failure 400 {object} map[string]string
// @Failure 503 {object} map[string]string "Shared state store unavailable; retry after Retry-After"
// @Router /auth/sso/{app_id}/{provider_id}/start [get]
func (h *Handler) Start(c *gin.Context) {
	appID, appErr := uuid.Parse(c.Param("app_id"))
	providerID, providerErr := uuid.Parse(c.Param("provider_id"))
	if appErr != nil || providerErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SSO application or provider"})
		return
	}
	if h.Login == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SSO is not configured"})
		return
	}
	result, err := h.Login.Start(c.Request.Context(), appID, providerID, c.Query("redirect_uri"))
	if IsStateUnavailable(err) {
		respondStateUnavailable(c)
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "SSO login could not be started"})
		return
	}
	setOrgSSOStateCookie(c, result.StateNonce)
	c.Redirect(http.StatusFound, result.AuthorizationURL)
}

// OIDCCallback validates the IdP response, resolves/JITs the user and redirects to the
// allow-listed frontend with a short-lived sso_code. Tokens are only issued by Exchange.
// @Summary Organisation OIDC callback
// @Tags SSO
// @Produce json
// @Param state query string true "Signed state"
// @Param code query string true "Authorization code"
// @Success 302 "Redirect to the frontend with sso_code"
// @Failure 400 {object} map[string]string
// @Failure 503 {object} map[string]string "Shared state store unavailable; retry after Retry-After"
// @Router /auth/sso/oidc/callback [get]
func (h *Handler) OIDCCallback(c *gin.Context) {
	state := c.Query("state")
	if h.AdminSSO != nil && IsAdminSSOState(state) {
		browserNonce, _ := c.Cookie(AdminSSOStateCookieName)
		h.AdminSSO.CompleteAdminOIDC(c, state, c.Query("code"), browserNonce)
		return
	}
	if h.Login == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SSO is not configured"})
		return
	}
	if c.Query("error") != "" {
		clearOrgSSOStateCookie(c)
		c.JSON(http.StatusBadRequest, gin.H{"error": "SSO login was not completed"})
		return
	}
	browserNonce, _ := c.Cookie(orgSSOStateCookieName)
	result, err := h.Login.Complete(c.Request.Context(), state, c.Query("code"), browserNonce)
	if IsStateUnavailable(err) {
		respondStateUnavailable(c)
		return
	}
	if err != nil {
		log.Printf("[sso] OIDC callback rejected: %v", err)
		clearOrgSSOStateCookie(c)
		c.JSON(http.StatusBadRequest, gin.H{"error": "SSO login was not completed"})
		return
	}
	c.Redirect(http.StatusFound, result.RedirectURL)
}

type ssoExchangeRequest struct {
	Code string `json:"code" binding:"required"`
}

// Exchange redeems the one-time sso_code for normal Auth API access/refresh tokens.
// @Summary Exchange SSO code for tokens
// @Tags SSO
// @Accept json
// @Produce json
// @Param request body map[string]string true "One-time sso_code"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 503 {object} map[string]string "Shared state store unavailable; retry after Retry-After"
// @Router /auth/sso/exchange [post]
func (h *Handler) Exchange(c *gin.Context) {
	if h.Login == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SSO is not configured"})
		return
	}
	var req ssoExchangeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SSO exchange request"})
		return
	}
	browserNonce, _ := c.Cookie(orgSSOStateCookieName)
	result, err := h.Login.Exchange(c.Request.Context(), req.Code, browserNonce,
		util.GetClientIP(c), c.Request.UserAgent())
	if IsStateUnavailable(err) {
		respondStateUnavailable(c)
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "SSO exchange failed"})
		return
	}
	clearOrgSSOStateCookie(c)
	c.JSON(http.StatusOK, gin.H{
		"access_token":  result.AccessToken,
		"refresh_token": result.RefreshToken,
	})
}

// respondStateUnavailable reports a shared-state outage as retryable. The browser-binding
// cookie is kept: state that was not consumed yet is still valid once Redis answers, and
// consumed state is refused by the store whatever the cookie says.
func respondStateUnavailable(c *gin.Context) {
	c.Header("Retry-After", redisstore.StateRetryAfterSeconds)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SSO is temporarily unavailable. Please try again."})
}

func orgSSOStateCookieAttrs() (secure bool, sameSite http.SameSite) {
	secure = gin.Mode() == gin.ReleaseMode
	switch strings.ToLower(strings.TrimSpace(os.Getenv("OAUTH_STATE_COOKIE_SAMESITE"))) {
	case "lax":
		sameSite = http.SameSiteLaxMode
	case "strict":
		sameSite = http.SameSiteStrictMode
	default:
		sameSite = http.SameSiteNoneMode
		secure = true
	}
	return secure, sameSite
}

func setOrgSSOStateCookie(c *gin.Context, nonce string) {
	secure, sameSite := orgSSOStateCookieAttrs()
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- HttpOnly always set; Secure/SameSite mirror the OAuth state cookie policy
		Name:     orgSSOStateCookieName,
		Value:    nonce,
		Path:     "/",
		MaxAge:   int(ssoLoginTTL / time.Second),
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}

func clearOrgSSOStateCookie(c *gin.Context) {
	secure, sameSite := orgSSOStateCookieAttrs()
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- mirrors setOrgSSOStateCookie attributes
		Name:     orgSSOStateCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}
