package orgsso

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	oidclib "github.com/coreos/go-oidc/v3/oidc"
	"github.com/crewjam/saml"
	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

const (
	AdminSSOStatePrefix     = "adminsso_"
	AdminSSOStateCookieName = "admin_sso_state_nonce"
	AdminSSOPurposeLogin    = "login"
	AdminSSOPurposeLink     = "link"
)

type adminLoginTransaction struct {
	OrganizationID string `json:"organization_id"`
	ProviderID     string `json:"provider_id"`
	Purpose        string `json:"purpose"`
	AdminID        string `json:"admin_id,omitempty"`
	RedirectTo     string `json:"redirect_to,omitempty"`
	OIDCNonce      string `json:"oidc_nonce,omitempty"`
	CodeVerifier   string `json:"code_verifier,omitempty"`
	RequestID      string `json:"request_id,omitempty"`
}

// AdminIdentity is the provider-verified identity returned by an admin SSO callback. It is
// never trusted for authorisation until the caller resolves an existing admin link and
// checks current organisation access.
type AdminIdentity struct {
	ProviderID     uuid.UUID
	OrganizationID uuid.UUID
	ProviderName   string
	Subject        string
	Email          string
	Purpose        string
	AdminID        string
	RedirectTo     string
}

// AdminStartResult is returned by the admin SSO start methods.
type AdminStartResult struct {
	AuthorizationURL string
	StateNonce       string
}

// AdminLoginService runs the upstream OIDC/SAML protocol for admin GUI SSO. It does not
// create admin sessions or links itself: the admin layer resolves the immutable subject to
// an existing AdminExternalIdentity and applies local 2FA/session/audit policy.
type AdminLoginService struct {
	Config      *Service
	State       StateStore
	ReplayCache saml.AssertionReplayCache
}

// NewAdminLoginService creates the upstream IdP protocol service for admin GUI SSO.
func NewAdminLoginService(config *Service, state StateStore) *AdminLoginService {
	return &AdminLoginService{
		Config:      config,
		State:       state,
		ReplayCache: NewRedisSAMLReplayCache(),
	}
}

// IsAdminSSOState reports whether an OAuth state or SAML RelayState belongs to an admin GUI
// SSO transaction rather than the app-user enterprise SSO flow.
func IsAdminSSOState(token string) bool {
	return strings.HasPrefix(token, AdminSSOStatePrefix)
}

// AdminSSOStatePurpose returns "login" or "link" for an admin SSO state token, or an empty
// string for another token. It is used for audit routing before the transaction is consumed.
func AdminSSOStatePurpose(token string) string {
	for _, purpose := range []string{AdminSSOPurposeLogin, AdminSSOPurposeLink} {
		if strings.HasPrefix(token, AdminSSOStatePrefix+purpose+"_") {
			return purpose
		}
	}
	return ""
}

// SetAdminSSOStateCookie stores the opaque browser binding for an admin SSO transaction.
func SetAdminSSOStateCookie(c *gin.Context, nonce string) {
	secure, sameSite := orgSSOStateCookieAttrs()
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- HttpOnly always set; Secure/SameSite mirror the OAuth state cookie policy
		Name:     AdminSSOStateCookieName,
		Value:    nonce,
		Path:     "/",
		MaxAge:   int(ssoLoginTTL / time.Second),
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}

// ClearAdminSSOStateCookie removes the admin SSO browser binding.
func ClearAdminSSOStateCookie(c *gin.Context) {
	secure, sameSite := orgSSOStateCookieAttrs()
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- mirrors SetAdminSSOStateCookie attributes
		Name:     AdminSSOStateCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	})
}

func (s *AdminLoginService) organizationHasVerifiedDomain(organizationID uuid.UUID) (bool, error) {
	if s.Config == nil || s.Config.Store == nil {
		return false, errors.New("SSO configuration is not available")
	}
	domains, err := s.Config.Store.VerifiedDomains(organizationID)
	if err != nil {
		return false, err
	}
	return len(domains) > 0, nil
}

// DiscoverProviders returns enabled OIDC/SAML providers for the organisation that owns the
// verified email domain. Unknown/unverified domains return no providers; the organisation
// list is never enumerated.
func (s *AdminLoginService) DiscoverProviders(email string) ([]models.OrganizationSSOProvider, error) {
	if s.Config == nil || s.Config.Store == nil {
		return nil, errors.New("SSO configuration is not available")
	}
	_, domain, err := normalizeEmail(email)
	if err != nil {
		return nil, nil
	}
	organizationID, err := s.Config.Store.OrganizationIDForVerifiedDomain(domain)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	providers, err := s.Config.Store.ListProviders(organizationID)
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

// Start validates the provider/purpose and starts an OIDC or SAML admin-login transaction.
func (s *AdminLoginService) Start(
	ctx context.Context,
	providerID uuid.UUID,
	purpose string,
	adminID string,
	redirectTo string,
) (*AdminStartResult, error) {
	if s.Config == nil || s.Config.Store == nil || s.State == nil {
		return nil, errors.New("admin SSO is not configured")
	}
	if purpose != AdminSSOPurposeLogin && purpose != AdminSSOPurposeLink {
		return nil, invalidf("admin SSO purpose is invalid")
	}
	if purpose == AdminSSOPurposeLink {
		if _, err := uuid.Parse(adminID); err != nil {
			return nil, invalidf("admin SSO link requires an authenticated admin")
		}
	} else if adminID != "" {
		return nil, invalidf("admin SSO login must not carry an admin ID")
	}
	provider, err := s.Config.Store.GetProviderByID(providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil || !provider.Enabled || (provider.Kind != KindOIDC && provider.Kind != KindSAML) {
		return nil, invalidf("SSO provider is not available")
	}
	if purpose == AdminSSOPurposeLogin {
		hasDomain, domainErr := s.organizationHasVerifiedDomain(provider.OrganizationID)
		if domainErr != nil {
			return nil, domainErr
		}
		if !hasDomain {
			return nil, invalidf("SSO login is not available for this provider")
		}
	}
	stateToken, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	stateToken = AdminSSOStatePrefix + purpose + "_" + stateToken
	transaction := adminLoginTransaction{
		OrganizationID: provider.OrganizationID.String(),
		ProviderID:     provider.ID.String(),
		Purpose:        purpose,
		AdminID:        adminID,
		RedirectTo:     redirectTo,
	}
	if provider.Kind == KindOIDC {
		document, discoveryErr := s.Config.fetchDiscovery(ctx, provider)
		if discoveryErr != nil {
			return nil, discoveryErr
		}
		verifier, verifierErr := randomToken(64)
		if verifierErr != nil {
			return nil, verifierErr
		}
		nonce, nonceErr := randomToken(32)
		if nonceErr != nil {
			return nil, nonceErr
		}
		transaction.CodeVerifier = verifier
		transaction.OIDCNonce = nonce
		encoded, marshalErr := json.Marshal(transaction)
		if marshalErr != nil {
			return nil, marshalErr
		}
		if saveErr := s.State.SaveLogin(stateToken, string(encoded), ssoLoginTTL); saveErr != nil {
			return nil, saveErr
		}
		authURL, urlErr := urlWithQuery(document.AuthorizationEndpoint, map[string]string{
			"client_id":             provider.OIDCClientID,
			"response_type":         "code",
			"redirect_uri":          s.Config.OIDCRedirectURI(),
			"scope":                 strings.Join(ProviderScopes(provider), " "),
			"state":                 stateToken,
			"nonce":                 nonce,
			"code_challenge":        oauth2.S256ChallengeFromVerifier(verifier),
			"code_challenge_method": "S256",
		})
		if urlErr != nil {
			return nil, urlErr
		}
		return &AdminStartResult{AuthorizationURL: authURL, StateNonce: stateToken}, nil
	}
	sp, spErr := s.Config.samlServiceProvider(provider)
	if spErr != nil {
		return nil, spErr
	}
	request, requestErr := sp.MakeAuthenticationRequest(provider.SAMLSsoURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if requestErr != nil || strings.TrimSpace(request.ID) == "" {
		return nil, invalidf("SAML authentication request could not be created")
	}
	transaction.RequestID = request.ID
	encoded, marshalErr := json.Marshal(transaction)
	if marshalErr != nil {
		return nil, marshalErr
	}
	if saveErr := s.State.SaveLogin(stateToken, string(encoded), ssoLoginTTL); saveErr != nil {
		return nil, saveErr
	}
	authURL, redirectErr := request.Redirect(stateToken, sp)
	if redirectErr != nil {
		return nil, invalidf("SAML authentication request redirect could not be created")
	}
	return &AdminStartResult{AuthorizationURL: authURL.String(), StateNonce: stateToken}, nil
}

// CompleteOIDC validates the OIDC callback and returns the provider-verified admin identity.
func (s *AdminLoginService) CompleteOIDC(
	ctx context.Context,
	stateToken string,
	code string,
	browserNonce string,
) (*AdminIdentity, error) {
	if s.Config == nil || s.Config.Store == nil || s.State == nil {
		return nil, errors.New("admin SSO is not configured")
	}
	if !IsAdminSSOState(stateToken) || browserNonce == "" ||
		subtle.ConstantTimeCompare([]byte(stateToken), []byte(browserNonce)) != 1 {
		return nil, invalidf("admin SSO state is not bound to this browser")
	}
	encoded, err := s.State.ConsumeLogin(stateToken)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, invalidf("admin SSO login was already completed or expired")
	}
	transaction, provider, err := s.transactionAndProvider(encoded, "")
	if err != nil {
		return nil, err
	}
	if provider.Kind != KindOIDC {
		return nil, invalidf("OIDC provider is not available")
	}
	if transaction.Purpose == AdminSSOPurposeLogin {
		hasDomain, domainErr := s.organizationHasVerifiedDomain(provider.OrganizationID)
		if domainErr != nil {
			return nil, domainErr
		}
		if !hasDomain {
			return nil, invalidf("SSO login is not available for this provider")
		}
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
	subject := strings.TrimSpace(idToken.Subject)
	if subject == "" {
		return nil, invalidf("OIDC subject is missing")
	}
	emailClaim := provider.OIDCEmailClaim
	if strings.TrimSpace(emailClaim) == "" {
		emailClaim = "email"
	}
	email, _ := claims[emailClaim].(string)
	return &AdminIdentity{
		ProviderID:     provider.ID,
		OrganizationID: provider.OrganizationID,
		ProviderName:   provider.Name,
		Subject:        subject,
		Email:          strings.TrimSpace(email),
		Purpose:        transaction.Purpose,
		AdminID:        transaction.AdminID,
		RedirectTo:     transaction.RedirectTo,
	}, nil
}

// CompleteSAML validates the SAML ACS response and returns the provider-verified admin
// identity.
func (s *AdminLoginService) CompleteSAML(
	ctx context.Context,
	providerID uuid.UUID,
	relayState string,
	browserNonce string,
	request *http.Request,
) (*AdminIdentity, error) {
	if request == nil || s.Config == nil || s.Config.Store == nil || s.State == nil || s.ReplayCache == nil {
		return nil, errors.New("admin SAML SSO is not configured")
	}
	if !IsAdminSSOState(relayState) || browserNonce == "" ||
		subtle.ConstantTimeCompare([]byte(relayState), []byte(browserNonce)) != 1 {
		return nil, invalidf("admin SAML login is not bound to this browser")
	}
	encoded, err := s.State.ConsumeLogin(relayState)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, invalidf("admin SAML login was already completed or expired")
	}
	transaction, provider, err := s.transactionAndProvider(encoded, providerID.String())
	if err != nil {
		return nil, err
	}
	if provider.Kind != KindSAML {
		return nil, invalidf("SAML provider is not available")
	}
	if transaction.Purpose == AdminSSOPurposeLogin {
		hasDomain, domainErr := s.organizationHasVerifiedDomain(provider.OrganizationID)
		if domainErr != nil {
			return nil, domainErr
		}
		if !hasDomain {
			return nil, invalidf("SSO login is not available for this provider")
		}
	}
	sp, err := s.Config.samlServiceProvider(provider)
	if err != nil {
		return nil, err
	}
	sp.ReplayCache = s.ReplayCache
	sp.MaxClockSkew = 2 * time.Minute
	sp.MaxIssueDelay = 10 * time.Minute
	sp.RejectSHA1Signatures = true
	sp.RejectExpiredIDPMetadata = true
	samlResponse := request.PostForm.Get("SAMLResponse")
	if len(samlResponse) > 2<<20 {
		return nil, invalidf("SAML response is too large")
	}
	decodedResponse, err := base64.StdEncoding.DecodeString(samlResponse)
	if err != nil {
		return nil, invalidf("SAML response is not valid base64")
	}
	upperResponse := strings.ToUpper(string(decodedResponse))
	if strings.Contains(upperResponse, "<!DOCTYPE") || strings.Contains(upperResponse, "<!ENTITY") {
		return nil, invalidf("SAML response must not contain DOCTYPE or entity declarations")
	}
	assertion, err := sp.ParseResponse(request, []string{transaction.RequestID})
	if err != nil {
		return nil, invalidf("SAML response validation failed")
	}
	if assertion == nil || assertion.Subject == nil || assertion.Subject.NameID == nil {
		return nil, invalidf("SAML response has no subject")
	}
	subject := strings.TrimSpace(assertion.Subject.NameID.Value)
	if subject == "" {
		return nil, invalidf("SAML response has no NameID")
	}
	emailRaw := samlAttribute(assertion, "email", "mail", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress", "urn:oid:0.9.2342.19200300.100.1.3")
	return &AdminIdentity{
		ProviderID:     provider.ID,
		OrganizationID: provider.OrganizationID,
		ProviderName:   provider.Name,
		Subject:        subject,
		Email:          strings.TrimSpace(emailRaw),
		Purpose:        transaction.Purpose,
		AdminID:        transaction.AdminID,
		RedirectTo:     transaction.RedirectTo,
	}, nil
}

func (s *AdminLoginService) transactionAndProvider(
	encoded string,
	expectedProviderID string,
) (*adminLoginTransaction, *models.OrganizationSSOProvider, error) {
	var transaction adminLoginTransaction
	if err := json.Unmarshal([]byte(encoded), &transaction); err != nil {
		return nil, nil, errors.New("invalid admin SSO transaction")
	}
	if transaction.ProviderID == "" || transaction.OrganizationID == "" ||
		(transaction.Purpose != AdminSSOPurposeLogin && transaction.Purpose != AdminSSOPurposeLink) {
		return nil, nil, invalidf("admin SSO transaction is invalid")
	}
	if expectedProviderID != "" && transaction.ProviderID != expectedProviderID {
		return nil, nil, invalidf("admin SSO provider does not match")
	}
	organizationID, err := uuid.Parse(transaction.OrganizationID)
	if err != nil {
		return nil, nil, errors.New("invalid admin SSO organization")
	}
	providerID, err := uuid.Parse(transaction.ProviderID)
	if err != nil {
		return nil, nil, errors.New("invalid admin SSO provider")
	}
	provider, err := s.Config.Store.GetProviderByID(providerID)
	if err != nil {
		return nil, nil, err
	}
	if provider == nil || !provider.Enabled || provider.OrganizationID != organizationID {
		return nil, nil, invalidf("SSO provider is not available")
	}
	if transaction.Purpose == AdminSSOPurposeLink {
		if _, err := uuid.Parse(transaction.AdminID); err != nil {
			return nil, nil, invalidf("admin SSO link transaction is invalid")
		}
	}
	return &transaction, provider, nil
}

func (s *AdminLoginService) clientSecret(provider *models.OrganizationSSOProvider) (string, error) {
	if s.Config.Cipher == nil || !s.Config.Cipher.Enabled() {
		return "", ErrEncryptionDisabled
	}
	secret, err := s.Config.Cipher.Decrypt(provider.OIDCClientSecretEnc, provider.OIDCClientSecretKeyVer)
	if err != nil {
		return "", invalidf("stored OIDC client secret cannot be decrypted")
	}
	return secret, nil
}
