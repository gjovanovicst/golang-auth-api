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

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type samlLoginTransaction struct {
	OrganizationID string `json:"organization_id"`
	ProviderID     string `json:"provider_id"`
	AppID          string `json:"app_id"`
	RedirectURI    string `json:"redirect_uri"`
	RequestID      string `json:"request_id"`
}

func (s *LoginService) startSAML(provider *models.OrganizationSSOProvider, appID uuid.UUID, redirectURI string) (*StartResult, error) {
	sp, err := s.Config.samlServiceProvider(provider)
	if err != nil {
		return nil, err
	}
	request, err := sp.MakeAuthenticationRequest(provider.SAMLSsoURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		return nil, invalidf("SAML authentication request could not be created")
	}
	if strings.TrimSpace(request.ID) == "" {
		return nil, errors.New("SAML authentication request has no ID")
	}
	relayState, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	transaction := samlLoginTransaction{
		OrganizationID: provider.OrganizationID.String(),
		ProviderID:     provider.ID.String(),
		AppID:          appID.String(),
		RedirectURI:    redirectURI,
		RequestID:      request.ID,
	}
	encoded, err := json.Marshal(transaction)
	if err != nil {
		return nil, err
	}
	if err := s.State.SaveLogin(relayState, string(encoded), ssoLoginTTL); err != nil {
		return nil, err
	}
	authURL, err := request.Redirect(relayState, sp)
	if err != nil {
		return nil, invalidf("SAML authentication request redirect could not be created")
	}
	return &StartResult{AuthorizationURL: authURL.String(), StateNonce: relayState}, nil
}

// CompleteSAML validates an ACS SAMLResponse against the provider metadata, consumes the
// request/replay state, resolves or JIT-provisions the identity and creates an exchange code.
func (s *LoginService) CompleteSAML(ctx context.Context, providerID uuid.UUID, relayState, browserNonce string, request *http.Request) (*CallbackResult, error) {
	if request == nil || s.State == nil || s.ReplayCache == nil {
		return nil, errors.New("SAML login is not configured")
	}
	if relayState == "" || browserNonce == "" || subtle.ConstantTimeCompare([]byte(relayState), []byte(browserNonce)) != 1 {
		return nil, invalidf("SAML login is not bound to this browser")
	}
	encoded, err := s.State.ConsumeLogin(relayState)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, invalidf("SAML login was already completed or expired")
	}
	var transaction samlLoginTransaction
	if err := json.Unmarshal([]byte(encoded), &transaction); err != nil {
		return nil, errors.New("invalid SAML login transaction")
	}
	if transaction.ProviderID != providerID.String() {
		return nil, invalidf("SAML login provider does not match")
	}
	organizationID, err := uuid.Parse(transaction.OrganizationID)
	if err != nil {
		return nil, errors.New("invalid SAML organization")
	}
	provider, err := s.Config.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil || !provider.Enabled || provider.Kind != KindSAML {
		return nil, invalidf("SAML provider is not available")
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
	nameID := strings.TrimSpace(assertion.Subject.NameID.Value)
	if nameID == "" {
		return nil, invalidf("SAML response has no NameID")
	}
	emailRaw := samlAttribute(assertion, "email", "mail", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress", "urn:oid:0.9.2342.19200300.100.1.3")
	if emailRaw == "" && strings.Contains(nameID, "@") {
		emailRaw = nameID
	}
	email, domain, err := normalizeEmail(emailRaw)
	if err != nil {
		return nil, invalidf("SAML response email attribute is missing or invalid")
	}
	allowed, err := s.domainAllowed(organizationID, provider, domain)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, invalidf("email domain is not allowed for this SAML provider")
	}
	appID, err := uuid.Parse(transaction.AppID)
	if err != nil {
		return nil, errors.New("invalid SAML application")
	}
	claims := map[string]interface{}{
		"name":        samlAttribute(assertion, "name", "displayName"),
		"given_name":  samlAttribute(assertion, "given_name", "givenName", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/givenname"),
		"family_name": samlAttribute(assertion, "family_name", "surname", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/surname"),
		"picture":     samlAttribute(assertion, "picture", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/upn"),
		"locale":      samlAttribute(assertion, "locale"),
	}
	userID, err := func() (uuid.UUID, error) {
		if s.ResolveIdentity != nil {
			return s.ResolveIdentity(provider, appID, email, nameID, claims)
		}
		return s.resolveIdentity(provider, appID, email, nameID, claims)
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
	return s.issueExchange(provider, appID, organizationID, userID, transaction.RedirectURI, relayState)
}

func samlAttribute(assertion *saml.Assertion, names ...string) string {
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			matched := false
			for _, name := range names {
				if attribute.Name == name || attribute.FriendlyName == name {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			for _, value := range attribute.Values {
				if strings.TrimSpace(value.Value) != "" {
					return strings.TrimSpace(value.Value)
				}
			}
		}
	}
	return ""
}
