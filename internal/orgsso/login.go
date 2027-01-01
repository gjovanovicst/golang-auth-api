package orgsso

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	oidclib "github.com/coreos/go-oidc/v3/oidc"
	"github.com/crewjam/saml"
	authlog "github.com/gjovanovicst/auth_api/internal/log"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/social"
	apperrors "github.com/gjovanovicst/auth_api/pkg/errors"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ssoLoginTTL    = 10 * time.Minute
	ssoExchangeTTL = 60 * time.Second
)

// LoginTransaction is the server-side half of an OIDC login. The signed OAuth state only
// carries app/redirect/nonce; the provider, organization, OIDC nonce and PKCE verifier stay
// server-side in Redis so they are never exposed to the IdP or browser URL.
type LoginTransaction struct {
	OrganizationID string `json:"organization_id"`
	ProviderID     string `json:"provider_id"`
	AppID          string `json:"app_id"`
	RedirectURI    string `json:"redirect_uri"`
	OIDCNonce      string `json:"oidc_nonce"`
	CodeVerifier   string `json:"code_verifier"`
}

type exchangePayload struct {
	AppID          string `json:"app_id"`
	UserID         string `json:"user_id"`
	OrganizationID string `json:"organization_id"`
	RedirectURI    string `json:"redirect_uri"`
	BrowserNonce   string `json:"browser_nonce"`
	ProviderName   string `json:"provider_name"`
}

// StartResult is returned by Start: the IdP authorization URL and the nonce that the
// handler must bind into the browser cookie.
type StartResult struct {
	AuthorizationURL string
	StateNonce       string
}

// CallbackResult is returned after a successful OIDC callback and exchange-code creation.
type CallbackResult struct {
	RedirectURL string
}

// ExchangeResult carries the normal Auth API token pair created for an SSO login.
type ExchangeResult struct {
	AccessToken  string
	RefreshToken string
}

// UserDirectory is the user-reference lookup used by login. It is implemented by
// *user.Repository; tests can supply a small fake.
type UserDirectory interface {
	GetOrganizationIDForApp(appID string) (uuid.UUID, error)
	CheckUserAppAccess(userID, appID, organizationID string) (bool, error)
}

// LoginService implements the OIDC SP login/callback and one-time exchange flow.
type LoginService struct {
	Config *Service
	DB     *gorm.DB
	Users  UserDirectory
	Social *social.Service
	State  StateStore
	// ReplayCache records SAML assertion IDs. Redis is the only non-test
	// implementation; in-memory caches live in _test.go files.
	ReplayCache saml.AssertionReplayCache
	// ResolveIdentity is an optional test seam; production uses the DB-backed
	// resolveIdentity method below.
	ResolveIdentity func(provider *models.OrganizationSSOProvider, appID uuid.UUID, email, subject string, claims map[string]interface{}) (uuid.UUID, error)
	Now             func() time.Time
}

// NewLoginService constructs the OIDC SP login/callback/exchange service.
func NewLoginService(config *Service, db *gorm.DB, users UserDirectory, socialService *social.Service, state StateStore) *LoginService {
	return &LoginService{
		Config:      config,
		DB:          db,
		Users:       users,
		Social:      socialService,
		State:       state,
		ReplayCache: NewRedisSAMLReplayCache(),
	}
}

func (s *LoginService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Providers returns the enabled OIDC and SAML providers for an application's organisation.
// The public login page receives only id/name/kind, never issuer/client/secret/domain config.
func (s *LoginService) Providers(appID uuid.UUID) ([]models.OrganizationSSOProvider, error) {
	if s.Users == nil {
		return nil, errors.New("user repository is not configured")
	}
	orgID, err := s.Users.GetOrganizationIDForApp(appID.String())
	if err != nil {
		return nil, invalidf("application not found")
	}
	providers, err := s.Config.Store.ListProviders(orgID)
	if err != nil {
		return nil, err
	}
	enabled := make([]models.OrganizationSSOProvider, 0, len(providers))
	for _, provider := range providers {
		if provider.Enabled && (provider.Kind == KindOIDC || provider.Kind == KindSAML) {
			enabled = append(enabled, provider)
		}
	}
	return enabled, nil
}

// BrandingForApp returns the effective organisation branding for an application's SSO
// login surface, including the organisation-name fallback.
func (s *LoginService) BrandingForApp(appID uuid.UUID) (Branding, error) {
	if s.Users == nil || s.Config == nil {
		return Branding{}, errors.New("SSO branding is not configured")
	}
	organizationID, err := s.Users.GetOrganizationIDForApp(appID.String())
	if err != nil {
		return Branding{}, invalidf("application not found")
	}
	return s.Config.ResolveBranding(organizationID)
}

// Start validates the app/provider, creates PKCE/state/login transaction and returns the
// IdP authorization URL.
func (s *LoginService) Start(ctx context.Context, appID, providerID uuid.UUID, redirectURI string) (*StartResult, error) {
	if s.Users == nil || s.State == nil {
		return nil, errors.New("sso login is not configured")
	}
	orgID, err := s.Users.GetOrganizationIDForApp(appID.String())
	if err != nil {
		return nil, invalidf("application not found")
	}
	provider, err := s.Config.Store.GetProvider(orgID, providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil || !provider.Enabled || (provider.Kind != KindOIDC && provider.Kind != KindSAML) {
		return nil, invalidf("SSO provider is not available")
	}
	redirectURI = strings.TrimSpace(redirectURI)
	if redirectURI == "" {
		redirectURI = social.GetDefaultRedirectURI()
	}
	if !social.IsAllowedRedirectURI(redirectURI) {
		return nil, invalidf("redirect URI is not allowed")
	}
	if provider.Kind == KindSAML {
		return s.startSAML(provider, appID, redirectURI)
	}
	document, err := s.Config.fetchDiscovery(ctx, provider)
	if err != nil {
		return nil, err
	}
	stateToken, state, err := social.NewOAuthState(redirectURI, appID.String(), social.FlowLogin, "")
	if err != nil {
		return nil, err
	}
	verifier, err := randomToken(64)
	if err != nil {
		return nil, err
	}
	oidcNonce, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	transaction := LoginTransaction{
		OrganizationID: orgID.String(),
		ProviderID:     provider.ID.String(),
		AppID:          appID.String(),
		RedirectURI:    redirectURI,
		OIDCNonce:      oidcNonce,
		CodeVerifier:   verifier,
	}
	encoded, err := json.Marshal(transaction)
	if err != nil {
		return nil, err
	}
	if err := s.State.SaveLogin(state.Nonce, string(encoded), ssoLoginTTL); err != nil {
		return nil, err
	}
	authURL, err := urlWithQuery(document.AuthorizationEndpoint, map[string]string{
		"client_id":             provider.OIDCClientID,
		"response_type":         "code",
		"redirect_uri":          s.Config.OIDCRedirectURI(),
		"scope":                 strings.Join(ProviderScopes(provider), " "),
		"state":                 stateToken,
		"nonce":                 oidcNonce,
		"code_challenge":        oauth2.S256ChallengeFromVerifier(verifier),
		"code_challenge_method": "S256",
	})
	if err != nil {
		return nil, err
	}
	return &StartResult{AuthorizationURL: authURL, StateNonce: state.Nonce}, nil
}

// Complete validates the callback, exchanges the code, verifies the ID token, resolves/JITs
// the identity and creates a short-lived browser-bound exchange code.
func (s *LoginService) Complete(ctx context.Context, stateToken, code, browserNonce string) (*CallbackResult, error) {
	state, err := social.ParseOAuthState(stateToken)
	if err != nil {
		return nil, invalidf("SSO state is invalid or expired")
	}
	if browserNonce == "" || subtle.ConstantTimeCompare([]byte(state.Nonce), []byte(browserNonce)) != 1 {
		return nil, invalidf("SSO state is not bound to this browser")
	}
	encodedTransaction, err := s.State.ConsumeLogin(state.Nonce)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(encodedTransaction) == "" {
		return nil, invalidf("SSO login was already completed or expired")
	}
	var transaction LoginTransaction
	if err := json.Unmarshal([]byte(encodedTransaction), &transaction); err != nil {
		return nil, errors.New("invalid SSO login transaction")
	}
	if transaction.AppID != state.AppID || transaction.RedirectURI != state.RedirectURI {
		return nil, invalidf("SSO state does not match the login transaction")
	}
	organizationID, err := uuid.Parse(transaction.OrganizationID)
	if err != nil {
		return nil, errors.New("invalid SSO organization")
	}
	providerID, err := uuid.Parse(transaction.ProviderID)
	if err != nil {
		return nil, errors.New("invalid SSO provider")
	}
	provider, err := s.Config.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil || !provider.Enabled || provider.Kind != KindOIDC {
		return nil, invalidf("SSO provider is not available")
	}
	document, err := s.Config.fetchDiscovery(ctx, provider)
	if err != nil {
		return nil, err
	}
	secret, err := s.clientSecret(provider)
	if err != nil {
		return nil, err
	}
	exchangeContext := context.WithValue(ctx, oauth2.HTTPClient, s.Config.outboundHTTPClient())
	oauthConfig := &oauth2.Config{
		ClientID:     provider.OIDCClientID,
		ClientSecret: secret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  document.AuthorizationEndpoint,
			TokenURL: document.TokenEndpoint,
		},
		RedirectURL: s.Config.OIDCRedirectURI(),
		Scopes:      ProviderScopes(provider),
	}
	token, err := oauthConfig.Exchange(exchangeContext, code, oauth2.SetAuthURLParam("code_verifier", transaction.CodeVerifier))
	if err != nil {
		return nil, invalidf("OIDC code exchange failed")
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	if strings.TrimSpace(rawIDToken) == "" {
		return nil, invalidf("OIDC provider did not return an ID token")
	}
	verifyContext := oidclib.ClientContext(ctx, s.Config.outboundHTTPClient())
	keySet := oidclib.NewRemoteKeySet(verifyContext, document.JWKSURI)
	verifier := oidclib.NewVerifier(document.Issuer, keySet, &oidclib.Config{ClientID: provider.OIDCClientID})
	idToken, err := verifier.Verify(verifyContext, rawIDToken)
	if err != nil {
		return nil, invalidf("OIDC ID token validation failed")
	}
	if idToken.Nonce == "" || subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(transaction.OIDCNonce)) != 1 {
		return nil, invalidf("OIDC nonce validation failed")
	}
	var claims map[string]interface{}
	if err := idToken.Claims(&claims); err != nil {
		return nil, invalidf("OIDC ID token claims are invalid")
	}
	if azp, _ := claims["azp"].(string); azp != "" && azp != provider.OIDCClientID {
		return nil, invalidf("OIDC authorized party does not match")
	} else if len(idToken.Audience) > 1 && azp == "" {
		return nil, invalidf("OIDC authorized party is missing")
	}
	emailClaim := provider.OIDCEmailClaim
	if strings.TrimSpace(emailClaim) == "" {
		emailClaim = "email"
	}
	emailRaw, _ := claims[emailClaim].(string)
	email, domain, err := normalizeEmail(emailRaw)
	if err != nil {
		return nil, invalidf("OIDC email claim is missing or invalid")
	}
	if !emailVerifiedClaim(claims, email) {
		return nil, invalidf("OIDC email is not verified")
	}
	allowed, err := s.domainAllowed(organizationID, provider, domain)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, invalidf("email domain is not allowed for this SSO provider")
	}
	appID, err := uuid.Parse(transaction.AppID)
	if err != nil {
		return nil, errors.New("invalid SSO application")
	}
	userID, err := func() (uuid.UUID, error) {
		if s.ResolveIdentity != nil {
			return s.ResolveIdentity(provider, appID, email, idToken.Subject, claims)
		}
		return s.resolveIdentity(provider, appID, email, idToken.Subject, claims)
	}()
	if err != nil {
		return nil, err
	}
	if s.Users != nil {
		hasAccess, accessErr := s.Users.CheckUserAppAccess(userID.String(), appID.String(), organizationID.String())
		if accessErr != nil {
			return nil, accessErr
		}
		if !hasAccess {
			return nil, invalidf("user does not have access to this application")
		}
	}
	return s.issueExchange(provider, appID, organizationID, userID, state.RedirectURI, state.Nonce)
}

func (s *LoginService) issueExchange(provider *models.OrganizationSSOProvider, appID, organizationID, userID uuid.UUID, redirectURI, browserNonce string) (*CallbackResult, error) {
	exchangeCode, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	exchange := exchangePayload{
		AppID:          appID.String(),
		UserID:         userID.String(),
		OrganizationID: organizationID.String(),
		RedirectURI:    redirectURI,
		BrowserNonce:   browserNonce,
		ProviderName:   provider.Name,
	}
	encodedExchange, err := json.Marshal(exchange)
	if err != nil {
		return nil, err
	}
	if err := s.State.SaveExchange(exchangeCode, string(encodedExchange), ssoExchangeTTL); err != nil {
		return nil, err
	}
	redirectURL, err := urlWithQuery(redirectURI, map[string]string{"sso_code": exchangeCode})
	if err != nil {
		return nil, err
	}
	return &CallbackResult{RedirectURL: redirectURL}, nil
}

// Exchange redeems the one-time code for Auth API tokens after verifying the browser binding.
func (s *LoginService) Exchange(ctx context.Context, code, browserNonce, ip, userAgent string) (*ExchangeResult, error) {
	if s.State == nil || s.Social == nil {
		return nil, errors.New("sso login is not configured")
	}
	if strings.TrimSpace(code) == "" || browserNonce == "" {
		return nil, invalidf("SSO exchange code is invalid or expired")
	}
	encoded, err := s.State.ConsumeExchange(code)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, invalidf("SSO exchange code is invalid or expired")
	}
	var payload exchangePayload
	if err := json.Unmarshal([]byte(encoded), &payload); err != nil {
		return nil, errors.New("invalid SSO exchange payload")
	}
	if payload.BrowserNonce == "" || subtle.ConstantTimeCompare([]byte(payload.BrowserNonce), []byte(browserNonce)) != 1 {
		return nil, invalidf("SSO exchange code is not bound to this browser")
	}
	appID, err := uuid.Parse(payload.AppID)
	if err != nil {
		return nil, errors.New("invalid SSO exchange application")
	}
	userID, err := uuid.Parse(payload.UserID)
	if err != nil {
		return nil, errors.New("invalid SSO exchange user")
	}
	organizationID, err := uuid.Parse(payload.OrganizationID)
	if err != nil {
		return nil, errors.New("invalid SSO exchange organization")
	}
	if s.Users != nil {
		hasAccess, accessErr := s.Users.CheckUserAppAccess(userID.String(), appID.String(), organizationID.String())
		if accessErr != nil {
			return nil, accessErr
		}
		if !hasAccess {
			return nil, invalidf("user does not have access to this application")
		}
	}
	accessToken, refreshToken, appErr := s.Social.CreateSessionOrTokens(appID.String(), userID.String(), ip, userAgent)
	if appErr != nil {
		return nil, sessionCreationError(appErr)
	}
	authlog.LogLogin(appID, userID, ip, userAgent, map[string]interface{}{
		"method":   "sso",
		"provider": payload.ProviderName,
	})
	return &ExchangeResult{AccessToken: accessToken, RefreshToken: refreshToken}, nil
}

// sessionCreationError keeps a session-store failure retryable. The exchange code is already
// spent, so the client has to sign in again, but the login itself was not invalid.
func sessionCreationError(appErr *apperrors.AppError) error {
	if appErr.Code >= http.StatusInternalServerError {
		return fmt.Errorf("failed to create SSO session: %w", redisstore.ErrStateUnavailable)
	}
	return errors.New("failed to create SSO session")
}

func (s *LoginService) clientSecret(provider *models.OrganizationSSOProvider) (string, error) {
	if s.Config.Cipher == nil || !s.Config.Cipher.Enabled() {
		return "", ErrEncryptionDisabled
	}
	secret, err := s.Config.Cipher.Decrypt(provider.OIDCClientSecretEnc, provider.OIDCClientSecretKeyVer)
	if err != nil {
		return "", invalidf("stored OIDC client secret cannot be decrypted")
	}
	return secret, nil
}

func (s *LoginService) domainAllowed(organizationID uuid.UUID, provider *models.OrganizationSSOProvider, domain string) (bool, error) {
	verified, err := s.Config.Store.IsVerifiedDomain(organizationID, domain)
	if err != nil {
		return false, err
	}
	if !verified {
		return false, nil
	}
	allowed := ProviderAllowedDomains(provider)
	if len(allowed) == 0 {
		return true, nil
	}
	for _, value := range allowed {
		if value == domain {
			return true, nil
		}
	}
	return false, nil
}

func normalizeEmail(raw string) (email, domain string, err error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" || len(value) > 320 || strings.Count(value, "@") != 1 {
		return "", "", errors.New("invalid email")
	}
	parts := strings.SplitN(value, "@", 2)
	if strings.TrimSpace(parts[0]) == "" || parts[0] != strings.TrimSpace(parts[0]) {
		return "", "", errors.New("invalid email")
	}
	normalizedDomain, err := NormalizeDomain(parts[1])
	if err != nil {
		return "", "", err
	}
	return parts[0] + "@" + normalizedDomain, normalizedDomain, nil
}

func claimTrue(value interface{}) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

// emailVerifiedClaim accepts the standard email_verified claim and Microsoft Entra ID's
// verified_primary_email optional claim. If Entra returns the verified address as a string,
// it must match the selected email claim.
func emailVerifiedClaim(claims map[string]interface{}, email string) bool {
	if claimTrue(claims["email_verified"]) {
		return true
	}
	switch value := claims["verified_primary_email"].(type) {
	case bool:
		return value
	case string:
		verified, _, err := normalizeEmail(value)
		return err == nil && verified == email
	default:
		return false
	}
}

func claimString(claims map[string]interface{}, key string) string {
	value, _ := claims[key].(string)
	return strings.TrimSpace(value)
}

// resolveIdentity finds or creates the organisation identity and links the upstream
// subject. JIT (when enabled) also grants the requested app and the configured default team.
func (s *LoginService) resolveIdentity(provider *models.OrganizationSSOProvider, appID uuid.UUID, email, subject string, claims map[string]interface{}) (uuid.UUID, error) {
	if s.DB == nil {
		return uuid.Nil, errors.New("database is not configured")
	}
	if strings.TrimSpace(subject) == "" {
		return uuid.Nil, invalidf("OIDC subject is missing")
	}
	var userID uuid.UUID
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var link models.UserExternalIdentity
		linkErr := tx.Where("provider_id = ? AND subject = ?", provider.ID, subject).First(&link).Error
		if linkErr == nil {
			var existing models.User
			if err := tx.First(&existing, "id = ?", link.UserID).Error; err != nil {
				return invalidf("linked SSO identity is not available")
			}
			if existing.OrganizationID != provider.OrganizationID || !existing.IsActive {
				return invalidf("linked SSO identity is not available")
			}
			userID = existing.ID
			now := s.now()
			if err := tx.Model(&link).Updates(map[string]interface{}{
				"email": email, "last_login_at": now,
			}).Error; err != nil {
				return err
			}
			if provider.JITEnabled {
				if err := s.grantAccess(tx, provider, appID, userID); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(linkErr, gorm.ErrRecordNotFound) {
			return linkErr
		}

		var existing models.User
		userErr := tx.Where("organization_id = ? AND lower(email) = lower(?)", provider.OrganizationID, email).First(&existing).Error
		if userErr == nil {
			if existing.OrganizationID != provider.OrganizationID || !existing.IsActive {
				return invalidf("SSO identity is not available")
			}
			var otherLink models.UserExternalIdentity
			otherErr := tx.Where("provider_id = ? AND user_id = ?", provider.ID, existing.ID).First(&otherLink).Error
			if otherErr == nil && otherLink.Subject != subject {
				return invalidf("this account is already linked to a different SSO subject")
			}
			if otherErr != nil && !errors.Is(otherErr, gorm.ErrRecordNotFound) {
				return otherErr
			}
			userID = existing.ID
		} else if errors.Is(userErr, gorm.ErrRecordNotFound) {
			if !provider.JITEnabled {
				return invalidf("SSO access is not provisioned for this identity")
			}
			existing = models.User{
				ID:             uuid.New(),
				OrganizationID: provider.OrganizationID,
				Email:          email,
				EmailVerified:  true,
				IsActive:       true,
				Name:           claimString(claims, "name"),
				FirstName:      claimString(claims, "given_name"),
				LastName:       claimString(claims, "family_name"),
				ProfilePicture: claimString(claims, "picture"),
				Locale:         claimString(claims, "locale"),
			}
			if err := tx.Create(&existing).Error; err != nil {
				return err
			}
			userID = existing.ID
		} else {
			return userErr
		}

		if provider.JITEnabled {
			if err := s.grantAccess(tx, provider, appID, userID); err != nil {
				return err
			}
		}
		now := s.now()
		return tx.Create(&models.UserExternalIdentity{
			ProviderID:  provider.ID,
			UserID:      userID,
			Subject:     subject,
			Email:       email,
			LastLoginAt: &now,
		}).Error
	})
	if err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}

func (s *LoginService) grantAccess(tx *gorm.DB, provider *models.OrganizationSSOProvider, appID, userID uuid.UUID) error {
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.UserAppMembership{
		UserID: userID,
		AppID:  appID,
		Source: "sso",
	}).Error; err != nil {
		return err
	}
	if provider.DefaultTeamID != nil {
		belongs, err := s.Config.Store.TeamBelongsToOrganization(provider.OrganizationID, *provider.DefaultTeamID)
		if err != nil {
			return err
		}
		if !belongs {
			return invalidf("default SSO team is no longer part of this organization")
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.TeamMember{
			TeamID: *provider.DefaultTeamID,
			UserID: userID,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

func urlWithQuery(target string, values map[string]string) (string, error) {
	parsed, err := url.Parse(target)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	for key, value := range values {
		query.Set(key, value)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
