package samlidp

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/gin-gonic/gin"
	authlog "github.com/gjovanovicst/auth_api/internal/log"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/util"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

const samlAuditRecordedKey = "saml_audit_recorded"

var errSAMLLoginTransaction = errors.New("saml login transaction is invalid or expired")

// reasonStateUnavailable is the audit reason for requests refused because the shared Redis
// state/replay store could not answer.
const reasonStateUnavailable = "state_store_unavailable"

func isStateUnavailable(err error) bool {
	return errors.Is(err, redisstore.ErrStateUnavailable)
}

func samlFailureReason(err error, fallback string) string {
	if isStateUnavailable(err) {
		return reasonStateUnavailable
	}
	return fallback
}

type loginSessionProvider struct {
	handler    *Handler
	appID      uuid.UUID
	ginContext *gin.Context
}

func (p *loginSessionProvider) GetSession(w http.ResponseWriter, r *http.Request, req *saml.IdpAuthnRequest) *saml.Session {
	if p.handler == nil || p.handler.State == nil {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return nil
	}
	if err := p.handler.startSAMLLogin(w, r, p.appID, req); err != nil {
		if p.ginContext != nil {
			p.handler.recordSSO(p.ginContext, p.appID, uuid.Nil, false, samlFailureReason(err, "login_start"), nil)
		}
		if isStateUnavailable(err) {
			w.Header().Set("Retry-After", redisstore.StateRetryAfterSeconds)
		}
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
	}
	return nil
}

type staticSAMLSessionProvider struct {
	handler   *Handler
	appID     uuid.UUID
	user      *models.User
	provider  *models.SAMLServiceProvider
	sessionID string
}

func (p *staticSAMLSessionProvider) GetSession(w http.ResponseWriter, _ *http.Request, req *saml.IdpAuthnRequest) *saml.Session {
	if p.handler == nil || p.handler.Service == nil {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return nil
	}
	session, err := buildSAMLSession(req, p.user, p.provider, p.sessionID, p.handler.Service.now())
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return nil
	}
	return session
}

// SSO handles SP-initiated SAML AuthnRequests (HTTP-Redirect and HTTP-POST bindings).
// @Summary Start SP-initiated SAML SSO
// @Description Validates a SAML AuthnRequest against the registered SP and redirects the browser to the app SAML login page. The response is issued only after the normal Auth API login/2FA/passkey flow and a user access token bound to the same app.
// @Tags SAML IdP
// @Accept x-www-form-urlencoded
// @Param app_id path string true "Application ID"
// @Param SAMLRequest query string false "Compressed SAML AuthnRequest (HTTP-Redirect binding)"
// @Param RelayState query string false "SP RelayState"
// @Success 302 "Redirect to the SAML login page"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 503 {string} string "Shared state store unavailable; retry after Retry-After"
// @Router /saml/idp/{app_id}/sso [get]
// @Router /saml/idp/{app_id}/sso [post]
func (h *Handler) SSO(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		http.Error(c.Writer, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	if h.Service == nil || h.State == nil || h.ReplayCache == nil {
		h.recordSSO(c, appID, uuid.Nil, false, "service_unavailable", nil)
		h.renderSAMLError(c, http.StatusServiceUnavailable, "Sign-in is unavailable. Return to the application and try again.")
		return
	}
	if c.Request.Method == http.MethodPost {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSAMLRequestBytes)
	}
	idp, err := h.Service.IdentityProvider(c.Request.Context(), appID)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrNotEnabled) || errors.Is(err, ErrValidation) {
			status = http.StatusBadRequest
		}
		h.recordSSO(c, appID, uuid.Nil, false, "idp_unavailable", map[string]interface{}{"status": status})
		h.renderSAMLError(c, status, "Sign-in could not be started. Return to the application and try again.")
		return
	}
	idp.ServiceProviderProvider = serviceProviderProvider{service: h.Service, applicationID: appID}
	idp.SessionProvider = &loginSessionProvider{handler: h, appID: appID, ginContext: c}
	idp.ReplayCache = h.ReplayCache
	idp.OnError = func(w http.ResponseWriter, r *http.Request, status int, handlerErr error) {
		if isStateUnavailable(handlerErr) {
			status = http.StatusServiceUnavailable
			w.Header().Set("Retry-After", redisstore.StateRetryAfterSeconds)
		}
		h.recordSSO(c, appID, uuid.Nil, false, samlFailureReason(handlerErr, "authn_request"), map[string]interface{}{"status": status})
		idp.DefaultOnError(w, r, status, handlerErr)
	}
	idp.ServeSSO(c.Writer, c.Request)
}

// LoginPage renders the browser login page for a validated AuthnRequest transaction.
// @Summary SAML IdP login page
// @Description Browser login page that uses the normal Auth API login, 2FA and passkey endpoints and then completes the SAML response with the resulting user access token.
// @Tags SAML IdP
// @Produce text/html
// @Param app_id path string true "Application ID"
// @Param state query string true "Browser-bound SAML login transaction state"
// @Success 200 {string} string "SAML login page HTML"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 503 {string} string "Shared state store unavailable; retry after Retry-After"
// @Router /saml/idp/{app_id}/login [get]
func (h *Handler) LoginPage(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		h.renderSAMLError(c, http.StatusNotFound, "This sign-in request is invalid or has expired.")
		return
	}
	if h.Service == nil || h.State == nil {
		h.renderSAMLError(c, http.StatusServiceUnavailable, "Sign-in is unavailable. Return to the application and try again.")
		return
	}
	state := strings.TrimSpace(c.Query("state"))
	if state == "" {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	cookie, err := c.Cookie(samlLoginCookieName)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie), []byte(state)) != 1 {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	payload, err := h.State.GetLogin(state)
	if err != nil {
		c.Header("Retry-After", redisstore.StateRetryAfterSeconds)
		h.renderSAMLError(c, http.StatusServiceUnavailable, "Sign-in is unavailable. Return to the application and try again.")
		return
	}
	if payload == "" {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	transaction, err := decodeLoginTransaction(payload)
	if err != nil || transaction.AppID != appID.String() || !transaction.ExpiresAt.After(h.Service.now()) {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	provider, err := h.Service.GetServiceProviderByEntityID(c.Request.Context(), appID, transaction.SPEntityID)
	if err != nil || !provider.Enabled {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	config, err := h.Service.GetConfig(c.Request.Context(), appID)
	if err != nil || config == nil || !config.Enabled {
		h.renderSAMLError(c, http.StatusBadRequest, "This sign-in request is invalid or has expired.")
		return
	}
	appName := ""
	passkeyLoginEnabled := false
	if h.Apps != nil {
		if app, appErr := h.Apps.GetAppByID(appID.String()); appErr == nil {
			appName = app.Name
			passkeyLoginEnabled = app.PasskeyLoginEnabled
		}
	}
	spName := transaction.SPName
	if spName == "" {
		spName = transaction.SPEntityID
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.HTML(http.StatusOK, "saml_login", gin.H{
		"AppID":               appID.String(),
		"AppName":             appName,
		"SPName":              spName,
		"State":               state,
		"PasskeyLoginEnabled": passkeyLoginEnabled,
		"Theme":               web.GetTheme(c),
	})
}

// CompleteSSO validates the browser login transaction and the Auth API access token
// supplied through AuthMiddlewareWithAccessCheck, then lets the shared IdentityProvider
// create and sign the SAML response. The route is registered with that middleware so
// token type, revocation, session validity and application access use the normal checks.
// @Summary Complete SP-initiated SAML SSO
// @Description Validates the browser-bound SAML login transaction and the normal Auth API access token, then returns the signed SAML Response HTML form for the registered SP ACS URL. The token's application must match app_id.
// @Tags SAML IdP
// @Accept json
// @Produce text/html
// @Security BearerAuth
// @Param app_id path string true "Application ID"
// @Param request body dto.SAMLSSOCompleteRequest true "SAML login transaction state"
// @Success 200 {string} string "SAML auto-post form"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 401 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 503 {string} string "Shared state store unavailable; retry after Retry-After"
// @Router /saml/idp/{app_id}/sso/complete [post]
func (h *Handler) CompleteSSO(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		http.Error(c.Writer, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	userIDString := c.GetString("userID")
	userID, _ := uuid.Parse(userIDString)
	if h.Service == nil || h.State == nil || h.ReplayCache == nil || h.Users == nil {
		h.failComplete(c, appID, userID, "service_unavailable", http.StatusServiceUnavailable, "")
		return
	}
	if c.GetString("appID") != appID.String() || userID == uuid.Nil {
		h.failComplete(c, appID, userID, "token_application_mismatch", http.StatusUnauthorized, "")
		return
	}
	user, err := h.Users.GetUserByID(userIDString)
	if err != nil || user == nil || !user.IsActive || !user.EmailVerified {
		h.failComplete(c, appID, userID, "user_not_eligible", http.StatusForbidden, "")
		return
	}
	var req dto.SAMLSSOCompleteRequest
	if err := c.ShouldBind(&req); err != nil || strings.TrimSpace(req.State) == "" {
		h.failComplete(c, appID, userID, "invalid_request", http.StatusBadRequest, "")
		return
	}
	req.State = strings.TrimSpace(req.State)
	cookie, err := c.Cookie(samlLoginCookieName)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie), []byte(req.State)) != 1 {
		h.failComplete(c, appID, userID, "login_cookie_mismatch", http.StatusBadRequest, "")
		return
	}
	payload, err := h.State.ConsumeLogin(req.State)
	if err != nil {
		c.Header("Retry-After", redisstore.StateRetryAfterSeconds)
		h.failComplete(c, appID, userID, reasonStateUnavailable, http.StatusServiceUnavailable, "")
		return
	}
	if payload == "" {
		h.failComplete(c, appID, userID, "state_not_found", http.StatusBadRequest, "")
		return
	}
	transaction, err := decodeLoginTransaction(payload)
	if err != nil || transaction.AppID != appID.String() || !transaction.ExpiresAt.After(h.Service.now()) {
		h.failComplete(c, appID, userID, "state_invalid", http.StatusBadRequest, "")
		return
	}
	provider, err := h.Service.GetServiceProviderByEntityID(c.Request.Context(), appID, transaction.SPEntityID)
	if err != nil || !provider.Enabled {
		h.failComplete(c, appID, userID, "sp_not_available", http.StatusBadRequest, transaction.SPEntityID)
		return
	}
	httpRequest, err := h.syntheticSSORequest(c, appID, transaction)
	if err != nil {
		h.failComplete(c, appID, userID, "request_replay_failed", http.StatusBadRequest, transaction.SPEntityID)
		return
	}
	idp, err := h.Service.IdentityProvider(c.Request.Context(), appID)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrNotEnabled) {
			status = http.StatusBadRequest
		}
		h.failComplete(c, appID, userID, "idp_unavailable", status, transaction.SPEntityID)
		return
	}
	idp.ServiceProviderProvider = serviceProviderProvider{service: h.Service, applicationID: appID}
	idp.SessionProvider = &staticSAMLSessionProvider{
		handler:   h,
		appID:     appID,
		user:      user,
		provider:  provider,
		sessionID: c.GetString("sessionID"),
	}
	idp.ReplayCache = h.ReplayCache
	idp.AssertionMaker = assertionReplayMaker{cache: h.ReplayCache}
	failed := false
	idp.OnError = func(w http.ResponseWriter, r *http.Request, status int, handlerErr error) {
		failed = true
		if isStateUnavailable(handlerErr) {
			status = http.StatusServiceUnavailable
			w.Header().Set("Retry-After", redisstore.StateRetryAfterSeconds)
		}
		h.recordSSO(c, appID, user.ID, false, samlFailureReason(handlerErr, "assertion_delivery"), map[string]interface{}{
			"status":       status,
			"sp_entity_id": transaction.SPEntityID,
			"request_id":   transaction.RequestID,
		})
		c.Set(samlAuditRecordedKey, true)
		idp.DefaultOnError(w, r, status, handlerErr)
	}
	idp.ServeSSO(c.Writer, httpRequest)
	h.clearSAMLLoginCookie(c.Writer, appID)
	if failed {
		return
	}
	if c.Writer.Status() >= http.StatusBadRequest {
		h.recordSSO(c, appID, user.ID, false, "assertion_no_session", map[string]interface{}{
			"status":       c.Writer.Status(),
			"sp_entity_id": transaction.SPEntityID,
			"request_id":   transaction.RequestID,
		})
		c.Set(samlAuditRecordedKey, true)
		return
	}
	h.recordSSO(c, appID, user.ID, true, "", map[string]interface{}{
		"sp_entity_id": transaction.SPEntityID,
		"request_id":   transaction.RequestID,
	})
}

// CompleteAuditMiddleware records an SSO failure when the shared authentication
// middleware or another pre-handler guard rejects the completion request.
func (h *Handler) CompleteAuditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if c.Writer.Status() < http.StatusBadRequest || c.GetBool(samlAuditRecordedKey) {
			return
		}
		appID, err := uuid.Parse(c.Param("app_id"))
		if err != nil {
			return
		}
		h.recordSSO(c, appID, uuid.Nil, false, "completion_rejected", map[string]interface{}{
			"status": c.Writer.Status(),
		})
	}
}

// SLO validates an SP-initiated LogoutRequest and returns a signed LogoutResponse. The
// local Auth API session remains authoritative and is not modified by this endpoint.
// @Summary SP-initiated SAML Single Logout
// @Description Validates a signed LogoutRequest from a registered SP and returns a signed LogoutResponse. Local Auth API sessions are not modified.
// @Tags SAML IdP
// @Accept x-www-form-urlencoded
// @Produce text/html
// @Param app_id path string true "Application ID"
// @Param SAMLRequest query string false "Compressed SAML LogoutRequest (HTTP-Redirect binding)"
// @Success 302 "Redirect to the registered SP SLO endpoint"
// @Failure 400 {object} dto.ErrorResponse
// @Failure 503 {string} string "Shared state store unavailable; retry after Retry-After"
// @Router /saml/idp/{app_id}/slo [get]
// @Router /saml/idp/{app_id}/slo [post]
func (h *Handler) SLO(c *gin.Context) {
	appID, err := uuid.Parse(c.Param("app_id"))
	if err != nil {
		http.Error(c.Writer, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	if h.Service == nil || h.ReplayCache == nil {
		h.recordSLO(c, appID, uuid.Nil, false, "service_unavailable", nil)
		h.renderSAMLError(c, http.StatusServiceUnavailable, "Single logout is unavailable. Return to the application and try again.")
		return
	}
	if c.Request.Method == http.MethodPost {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSAMLRequestBytes)
	}
	idp, err := h.Service.IdentityProvider(c.Request.Context(), appID)
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrNotEnabled) || errors.Is(err, ErrValidation) {
			status = http.StatusBadRequest
		}
		h.recordSLO(c, appID, uuid.Nil, false, "idp_unavailable", map[string]interface{}{"status": status})
		h.renderSAMLError(c, status, "Single logout could not be completed. Return to the application and try again.")
		return
	}
	idp.ServiceProviderProvider = serviceProviderProvider{service: h.Service, applicationID: appID}
	idp.ReplayCache = h.ReplayCache
	req, err := saml.NewIdpLogoutRequest(idp, c.Request)
	if err != nil {
		h.recordSLO(c, appID, uuid.Nil, false, "logout_request_parse", nil)
		http.Error(c.Writer, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	if err := req.Validate(); err != nil {
		if isStateUnavailable(err) {
			h.recordSLO(c, appID, uuid.Nil, false, reasonStateUnavailable, nil)
			c.Header("Retry-After", redisstore.StateRetryAfterSeconds)
			h.renderSAMLError(c, http.StatusServiceUnavailable, "Single logout is unavailable. Return to the application and try again.")
			return
		}
		h.recordSLO(c, appID, uuid.Nil, false, "logout_request_validation", nil)
		http.Error(c.Writer, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	userID := logoutUserID(req)
	resp := req.MakeLogoutResponse(saml.StatusSuccess)
	if err := req.WriteLogoutResponse(c.Writer, resp); err != nil {
		h.recordSLO(c, appID, userID, false, "logout_response", map[string]interface{}{
			"sp_entity_id": req.ServiceProviderMetadata.EntityID,
			"request_id":   req.Request.ID,
		})
		http.Error(c.Writer, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	h.recordSLO(c, appID, userID, true, "", map[string]interface{}{
		"sp_entity_id":          req.ServiceProviderMetadata.EntityID,
		"request_id":            req.Request.ID,
		"local_session_revoked": false,
	})
}

func (h *Handler) startSAMLLogin(
	w http.ResponseWriter,
	r *http.Request,
	appID uuid.UUID,
	req *saml.IdpAuthnRequest,
) error {
	if h.Service == nil || h.State == nil || req == nil || req.HTTPRequest == nil {
		return errors.New("saml login is not configured")
	}
	nonce, err := randomSAMLToken(32)
	if err != nil {
		return err
	}
	spName := req.ServiceProviderMetadata.EntityID
	if provider, lookupErr := h.Service.GetServiceProviderByEntityID(r.Context(), appID, spName); lookupErr == nil {
		spName = provider.Name
	}
	postForm := map[string]string{}
	if req.HTTPRequest.Method == http.MethodPost {
		for key, values := range req.HTTPRequest.PostForm {
			if len(values) > 0 {
				postForm[key] = values[0]
			}
		}
	}
	transaction := LoginTransaction{
		AppID:      appID.String(),
		SPEntityID: req.ServiceProviderMetadata.EntityID,
		SPName:     spName,
		RequestID:  req.Request.ID,
		RelayState: req.RelayState,
		Method:     req.HTTPRequest.Method,
		RawQuery:   req.HTTPRequest.URL.RawQuery,
		PostForm:   postForm,
		ExpiresAt:  h.Service.now().Add(samlLoginStateTTL),
	}
	encoded, err := json.Marshal(transaction)
	if err != nil {
		return err
	}
	if err := h.State.SaveLogin(nonce, string(encoded), samlLoginStateTTL); err != nil {
		return err
	}
	h.setSAMLLoginCookie(w, appID, nonce)
	target := "/saml/idp/" + appID.String() + "/login?state=" + url.QueryEscape(nonce)
	http.Redirect(w, r, target, http.StatusFound)
	return nil
}

func (h *Handler) syntheticSSORequest(c *gin.Context, appID uuid.UUID, transaction *LoginTransaction) (*http.Request, error) {
	ssoURL := h.Service.SSOURL(appID)
	var req *http.Request
	var err error
	switch transaction.Method {
	case http.MethodGet:
		parsed, parseErr := url.Parse(ssoURL)
		if parseErr != nil {
			return nil, parseErr
		}
		parsed.RawQuery = transaction.RawQuery
		req, err = http.NewRequest(http.MethodGet, parsed.String(), nil)
	case http.MethodPost:
		values := url.Values{}
		for key, value := range transaction.PostForm {
			values.Set(key, value)
		}
		body := values.Encode()
		req, err = http.NewRequest(http.MethodPost, ssoURL, strings.NewReader(body))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	default:
		return nil, errors.New("unsupported SAML request binding")
	}
	if err != nil {
		return nil, err
	}
	// RemoteAddr stays empty, so the assertion carries no client address. Behind a proxy it
	// would be the proxy's address, and over IPv4/IPv6 the SP may see another one; an SP that
	// compares the address would then refuse a valid assertion.
	req.Header.Set("User-Agent", c.Request.UserAgent())
	return req, nil
}

func decodeLoginTransaction(payload string) (*LoginTransaction, error) {
	var transaction LoginTransaction
	if err := json.Unmarshal([]byte(payload), &transaction); err != nil {
		return nil, errSAMLLoginTransaction
	}
	if transaction.AppID == "" || transaction.SPEntityID == "" || transaction.RequestID == "" ||
		transaction.ExpiresAt.IsZero() {
		return nil, errSAMLLoginTransaction
	}
	return &transaction, nil
}

func (h *Handler) samlLoginCookiePath(appID uuid.UUID) string {
	return "/saml/idp/" + appID.String()
}

func (h *Handler) setSAMLLoginCookie(w http.ResponseWriter, appID uuid.UUID, nonce string) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows PUBLIC_URL HTTPS; HttpOnly and SameSite are always set
		Name:     samlLoginCookieName,
		Value:    nonce,
		Path:     h.samlLoginCookiePath(appID),
		MaxAge:   int(samlLoginStateTTL / time.Second),
		HttpOnly: true,
		Secure:   h.Service != nil && strings.HasPrefix(strings.ToLower(h.Service.PublicURL), "https://"),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSAMLLoginCookie(w http.ResponseWriter, appID uuid.UUID) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure follows PUBLIC_URL HTTPS; HttpOnly and SameSite are always set
		Name:     samlLoginCookieName,
		Value:    "",
		Path:     h.samlLoginCookiePath(appID),
		MaxAge:   -1,
		Expires:  time.Unix(1, 0).UTC(),
		HttpOnly: true,
		Secure:   h.Service != nil && strings.HasPrefix(strings.ToLower(h.Service.PublicURL), "https://"),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) renderSAMLError(c *gin.Context, status int, message string) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.HTML(status, "saml_error", gin.H{
		"Message": message,
		"Theme":   web.GetTheme(c),
	})
}

func (h *Handler) failComplete(
	c *gin.Context,
	appID, userID uuid.UUID,
	reason string,
	status int,
	spEntityID string,
) {
	details := map[string]interface{}{"status": status}
	if spEntityID != "" {
		details["sp_entity_id"] = spEntityID
	}
	h.recordSSO(c, appID, userID, false, reason, details)
	c.Set(samlAuditRecordedKey, true)
	c.Header("Cache-Control", "no-store")
	c.String(status, "Sign-in could not be completed. Return to the application and try again.")
}

func logoutUserID(req *saml.IdpLogoutRequest) uuid.UUID {
	if req == nil || req.Request.NameID == nil {
		return uuid.Nil
	}
	if parsed, err := uuid.Parse(req.Request.NameID.Value); err == nil {
		return parsed
	}
	return uuid.Nil
}

func (h *Handler) recordSSO(
	c *gin.Context,
	appID, userID uuid.UUID,
	success bool,
	reason string,
	details map[string]interface{},
) {
	ipAddress, userAgent := util.GetClientInfo(c)
	if details == nil {
		details = map[string]interface{}{}
	}
	details["success"] = success
	if reason != "" {
		details["reason"] = reason
	}
	authlog.LogSAMLIdPSSO(appID, userID, ipAddress, userAgent, details)
}

func (h *Handler) recordSLO(
	c *gin.Context,
	appID, userID uuid.UUID,
	success bool,
	reason string,
	details map[string]interface{},
) {
	ipAddress, userAgent := util.GetClientInfo(c)
	if details == nil {
		details = map[string]interface{}{}
	}
	details["success"] = success
	if reason != "" {
		details["reason"] = reason
	}
	authlog.LogSAMLIdPSLO(appID, userID, ipAddress, userAgent, details)
}
