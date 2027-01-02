package orgsso

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"golang.org/x/net/idna"
	"gorm.io/datatypes"
)

const (
	KindOIDC = "oidc"
	KindSAML = "saml"

	maxOIDCDiscoveryBytes = 1 << 20
	maxOIDCJWKSBytes      = 1 << 20
)

var (
	ErrDomainNotFound     = errors.New("organization domain not found")
	ErrDomainTaken        = errors.New("domain is already claimed by an organization")
	ErrProviderNotFound   = errors.New("organization SSO provider not found")
	ErrProviderNameTaken  = errors.New("an SSO provider with this name already exists in this organization")
	ErrPolicyNotFound     = errors.New("organization SSO policy not found")
	ErrEncryptionDisabled = errors.New("enterprise SSO secret encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")
	domainLabelPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// InputError is a safe validation/configuration error whose message may be returned to an
// authenticated admin. Storage/network errors are deliberately not wrapped in this type.
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

func invalidf(format string, args ...interface{}) error {
	return &InputError{Message: fmt.Sprintf(format, args...)}
}

// Service holds organisation SSO configuration and domain verification. It has no knowledge
// of login-session issuance; the OIDC login slice will compose this service with the
// existing session/RBAC services.
type Service struct {
	Store      Store
	Cipher     *webhook.Cipher
	HTTPClient *http.Client
	LookupTXT  func(ctx context.Context, name string) ([]string, error)
	Now        func() time.Time
	// PublicURL is the externally reachable API base used for the OIDC redirect URI and
	// SP metadata. It is configured from PUBLIC_URL.
	PublicURL string
}

// NewService constructs the configuration service.
func NewService(store Store, cipher *webhook.Cipher) *Service {
	return &Service{
		Store:      store,
		Cipher:     cipher,
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
		LookupTXT: func(ctx context.Context, name string) ([]string, error) {
			return net.DefaultResolver.LookupTXT(ctx, name)
		},
		Now: time.Now,
	}
}

// OIDCProviderInput is the full admin-supplied OIDC provider configuration. ClientSecret is
// required on create and optional on update (empty keeps the stored ciphertext).
type OIDCProviderInput struct {
	Name                string
	Enabled             bool
	JITEnabled          bool
	DefaultTeamID       *uuid.UUID
	AllowedEmailDomains []string
	Issuer              string
	DiscoveryURL        string
	ClientID            string
	ClientSecret        string
	Scopes              []string
	EmailClaim          string
	GroupsClaim         string
}

// OIDCTestResult is the safe result of discovery/JWKS verification.
type OIDCTestResult struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	JWKSCount             int    `json:"jwks_count"`
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) httpClient() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (s *Service) outboundHTTPClient() *http.Client {
	base := s.httpClient()
	client := *base
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return errors.New("redirects are not allowed for OIDC requests")
	}
	return &client
}

// OIDCRedirectURI is the callback URL registered with every upstream OIDC provider. It
// is derived from PUBLIC_URL and must be stable across instances.
func (s *Service) OIDCRedirectURI() string {
	base := strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	return base + "/auth/sso/oidc/callback"
}

// NormalizeDomain validates and normalises an email domain. Wildcards, URLs, ports, IPs and
// non-IDNA labels are rejected; the result is lower-case ASCII.
func NormalizeDomain(raw string) (string, error) {
	value := strings.TrimSpace(strings.ToLower(raw))
	value = strings.TrimPrefix(value, "@")
	value = strings.TrimSuffix(value, ".")
	if value == "" || len(value) > 253 || strings.ContainsAny(value, "/\\:@?&# \t\r\n") {
		return "", invalidf("invalid email domain")
	}
	ascii, err := idna.Lookup.ToASCII(value)
	if err != nil || ascii == "" || len(ascii) > 253 {
		return "", invalidf("invalid email domain")
	}
	labels := strings.Split(ascii, ".")
	if len(labels) < 2 {
		return "", invalidf("email domain must contain at least one dot")
	}
	for _, label := range labels {
		if !domainLabelPattern.MatchString(label) {
			return "", invalidf("invalid email domain")
		}
	}
	return ascii, nil
}

func (s *Service) normalizedAllowedDomains(organizationID uuid.UUID, values []string) ([]string, error) {
	domains := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		domain, err := NormalizeDomain(raw)
		if err != nil {
			return nil, err
		}
		if seen[domain] {
			continue
		}
		ok, verifyErr := s.Store.IsVerifiedDomain(organizationID, domain)
		if verifyErr != nil {
			return nil, verifyErr
		}
		if !ok {
			return nil, invalidf("email domain %q is not verified for this organization", domain)
		}
		seen[domain] = true
		domains = append(domains, domain)
	}
	return domains, nil
}

func encodeStrings(values []string) datatypes.JSON {
	if values == nil {
		values = []string{}
	}
	encoded, _ := json.Marshal(values)
	return datatypes.JSON(encoded)
}

func decodeStrings(raw datatypes.JSON) []string {
	var values []string
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &values)
	}
	return values
}

// ProviderAllowedDomains returns the provider's decoded allowed email domains.
func ProviderAllowedDomains(provider *models.OrganizationSSOProvider) []string {
	if provider == nil {
		return []string{}
	}
	return decodeStrings(provider.AllowedEmailDomains)
}

// ProviderScopes returns the provider's decoded OIDC scopes.
func ProviderScopes(provider *models.OrganizationSSOProvider) []string {
	if provider == nil {
		return []string{}
	}
	return decodeStrings(provider.OIDCScopes)
}

// ProviderSAMLCertificateCount returns the number of parsed IdP signing certificates.
func ProviderSAMLCertificateCount(provider *models.OrganizationSSOProvider) int {
	if provider == nil {
		return 0
	}
	return len(decodeStrings(provider.SAMLSigningCerts))
}

// ListDomains returns an organisation's domains.
func (s *Service) ListDomains(organizationID uuid.UUID) ([]models.OrganizationDomain, error) {
	return s.Store.ListDomains(organizationID)
}

// CreateDomain claims a not-yet-verified domain for an organisation and returns the DNS TXT
// verification challenge.
func (s *Service) CreateDomain(organizationID uuid.UUID, rawDomain string) (*models.OrganizationDomain, error) {
	domain, err := NormalizeDomain(rawDomain)
	if err != nil {
		return nil, err
	}
	exists, err := s.Store.DomainExists(domain)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrDomainTaken
	}
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}
	record := &models.OrganizationDomain{
		OrganizationID:    organizationID,
		Domain:            domain,
		VerificationToken: base64.RawURLEncoding.EncodeToString(tokenBytes),
	}
	if err := s.Store.CreateDomain(record); err != nil {
		return nil, err
	}
	return record, nil
}

// VerifyDomain checks the DNS TXT challenge and marks the domain verified.
func (s *Service) VerifyDomain(ctx context.Context, organizationID, domainID uuid.UUID) (*models.OrganizationDomain, error) {
	record, err := s.Store.GetDomain(organizationID, domainID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, ErrDomainNotFound
	}
	if record.VerifiedAt != nil {
		return record, nil
	}
	txtName := "_authapi-verify." + record.Domain
	txtValues, err := s.LookupTXT(ctx, txtName)
	if err != nil {
		return nil, invalidf("DNS TXT lookup failed for %s", txtName)
	}
	wanted := "authapi-domain-verification=" + record.VerificationToken
	matched := false
	for _, value := range txtValues {
		if strings.TrimSpace(value) == wanted {
			matched = true
			break
		}
	}
	if !matched {
		return nil, invalidf("DNS TXT record %s does not contain the verification token", txtName)
	}
	now := s.now()
	if err := s.Store.MarkDomainVerified(record.ID, now); err != nil {
		return nil, err
	}
	record.VerifiedAt = &now
	return record, nil
}

// DeleteDomain removes a domain claim. It refuses to delete a verified domain that is
// explicitly listed by an enabled SSO provider; the admin must remove that allowance first.
func (s *Service) DeleteDomain(organizationID, domainID uuid.UUID) error {
	record, err := s.Store.GetDomain(organizationID, domainID)
	if err != nil {
		return err
	}
	if record == nil {
		return ErrDomainNotFound
	}
	providers, err := s.Store.ListProviders(organizationID)
	if err != nil {
		return err
	}
	for _, provider := range providers {
		for _, allowed := range decodeStrings(provider.AllowedEmailDomains) {
			if allowed == record.Domain && provider.Enabled {
				return invalidf("domain %q is used by enabled SSO provider %q", record.Domain, provider.Name)
			}
		}
	}
	return s.Store.DeleteDomain(organizationID, domainID)
}

// ListProviders returns all upstream providers for an organisation.
func (s *Service) ListProviders(organizationID uuid.UUID) ([]models.OrganizationSSOProvider, error) {
	return s.Store.ListProviders(organizationID)
}

// GetProvider returns one upstream provider in the organisation, or nil when absent.
func (s *Service) GetProvider(organizationID, providerID uuid.UUID) (*models.OrganizationSSOProvider, error) {
	return s.Store.GetProvider(organizationID, providerID)
}

func (s *Service) ensureUniqueProviderName(organizationID uuid.UUID, name string, excludeID uuid.UUID) error {
	providers, err := s.Store.ListProviders(organizationID)
	if err != nil {
		return err
	}
	for _, provider := range providers {
		if provider.Name == name && provider.ID != excludeID {
			return ErrProviderNameTaken
		}
	}
	return nil
}

// CreateOIDCProvider validates and stores an OIDC upstream provider. If enabled, discovery
// and JWKS fetching must succeed before the row is stored.
func (s *Service) CreateOIDCProvider(ctx context.Context, organizationID uuid.UUID, input OIDCProviderInput) (*models.OrganizationSSOProvider, error) {
	provider, err := s.buildOIDCProvider(ctx, organizationID, nil, input, true)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CreateProvider(provider); err != nil {
		return nil, translateProviderWriteError(err)
	}
	return provider, nil
}

// UpdateOIDCProvider updates a provider. An empty ClientSecret keeps the stored secret. If
// the provider ends up enabled, the new discovery/JWKS configuration is tested first.
func (s *Service) UpdateOIDCProvider(ctx context.Context, organizationID, providerID uuid.UUID, input OIDCProviderInput) (*models.OrganizationSSOProvider, error) {
	existing, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrProviderNotFound
	}
	if existing.Kind != KindOIDC {
		return nil, invalidf("provider is not an OIDC provider")
	}
	provider, err := s.buildOIDCProvider(ctx, organizationID, existing, input, false)
	if err != nil {
		return nil, err
	}
	if err := s.Store.UpdateProvider(provider); err != nil {
		return nil, translateProviderWriteError(err)
	}
	return provider, nil
}

func (s *Service) buildOIDCProvider(ctx context.Context, organizationID uuid.UUID, existing *models.OrganizationSSOProvider, input OIDCProviderInput, creating bool) (*models.OrganizationSSOProvider, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, invalidf("provider name is required")
	}
	var excludeID uuid.UUID
	if existing != nil {
		excludeID = existing.ID
	}
	if err := s.ensureUniqueProviderName(organizationID, name, excludeID); err != nil {
		return nil, err
	}
	issuer := strings.TrimRight(strings.TrimSpace(input.Issuer), "/")
	if issuer == "" {
		return nil, invalidf("OIDC issuer is required")
	}
	if err := validateOutboundURL(issuer); err != nil {
		return nil, invalidf("invalid OIDC issuer URL")
	}
	discoveryURL := strings.TrimSpace(input.DiscoveryURL)
	if discoveryURL == "" {
		discoveryURL = issuer + "/.well-known/openid-configuration"
	}
	if err := validateOutboundURL(discoveryURL); err != nil {
		return nil, invalidf("invalid OIDC discovery URL")
	}
	clientID := strings.TrimSpace(input.ClientID)
	if clientID == "" {
		return nil, invalidf("OIDC client_id is required")
	}
	clientSecret := strings.TrimSpace(input.ClientSecret)
	if creating && clientSecret == "" {
		return nil, invalidf("OIDC client_secret is required")
	}
	allowedDomains, err := s.normalizedAllowedDomains(organizationID, input.AllowedEmailDomains)
	if err != nil {
		return nil, err
	}
	if input.DefaultTeamID != nil {
		belongs, teamErr := s.Store.TeamBelongsToOrganization(organizationID, *input.DefaultTeamID)
		if teamErr != nil {
			return nil, teamErr
		}
		if !belongs {
			return nil, invalidf("default_team_id does not belong to this organization")
		}
	}
	scopes, err := normalizeScopes(input.Scopes)
	if err != nil {
		return nil, err
	}
	emailClaim := strings.TrimSpace(input.EmailClaim)
	if emailClaim == "" {
		emailClaim = "email"
	}
	groupsClaim := strings.TrimSpace(input.GroupsClaim)
	if groupsClaim == "" {
		groupsClaim = "groups"
	}

	var provider *models.OrganizationSSOProvider
	if existing == nil {
		provider = &models.OrganizationSSOProvider{OrganizationID: organizationID, Kind: KindOIDC}
	} else {
		copy := *existing
		provider = &copy
	}
	provider.Name = name
	provider.Enabled = input.Enabled
	provider.JITEnabled = input.JITEnabled
	provider.DefaultTeamID = input.DefaultTeamID
	provider.AllowedEmailDomains = encodeStrings(allowedDomains)
	provider.OIDCIssuer = issuer
	provider.OIDCDiscoveryURL = discoveryURL
	provider.OIDCClientID = clientID
	provider.OIDCScopes = encodeStrings(scopes)
	provider.OIDCEmailClaim = emailClaim
	provider.OIDCGroupsClaim = groupsClaim

	if clientSecret != "" {
		if s.Cipher == nil || !s.Cipher.Enabled() {
			return nil, ErrEncryptionDisabled
		}
		encrypted, version, encErr := s.Cipher.Encrypt(clientSecret)
		if encErr != nil {
			return nil, encErr
		}
		provider.OIDCClientSecretEnc = encrypted
		provider.OIDCClientSecretKeyVer = version
	}
	if provider.OIDCClientSecretEnc == nil || len(provider.OIDCClientSecretEnc) == 0 {
		return nil, invalidf("OIDC client_secret is required")
	}
	if provider.Enabled {
		if err := s.validateProviderSecret(provider); err != nil {
			return nil, err
		}
		if _, err := s.testOIDC(ctx, provider); err != nil {
			if creating {
				return nil, err
			}
			return nil, err
		}
	}
	return provider, nil
}

func normalizeScopes(raw []string) ([]string, error) {
	scopes := make([]string, 0, len(raw)+1)
	seen := map[string]bool{}
	for _, value := range raw {
		for _, scope := range strings.Fields(value) {
			scope = strings.TrimSpace(scope)
			if scope == "" || seen[scope] {
				continue
			}
			if len(scope) > 100 || strings.ContainsAny(scope, " \t\r\n\"'\\") {
				return nil, invalidf("invalid OIDC scope")
			}
			seen[scope] = true
			scopes = append(scopes, scope)
		}
	}
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}
	if !seen["openid"] {
		scopes = append([]string{"openid"}, scopes...)
	}
	return scopes, nil
}

func (s *Service) validateProviderSecret(provider *models.OrganizationSSOProvider) error {
	if s.Cipher == nil || !s.Cipher.Enabled() {
		return ErrEncryptionDisabled
	}
	if len(provider.OIDCClientSecretEnc) == 0 {
		return invalidf("OIDC client_secret is required")
	}
	if _, err := s.Cipher.Decrypt(provider.OIDCClientSecretEnc, provider.OIDCClientSecretKeyVer); err != nil {
		return invalidf("stored OIDC client secret cannot be decrypted with the configured keyring")
	}
	return nil
}

// DeleteProvider removes any upstream provider in the organisation.
func (s *Service) DeleteProvider(organizationID, providerID uuid.UUID) error {
	existing, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrProviderNotFound
	}
	return s.Store.DeleteProvider(organizationID, providerID)
}

// DeleteOIDCProvider removes an upstream OIDC provider. The caller must not rely on this for
// audit/identity cleanup; external-identity rows are removed by the database cascade.
func (s *Service) DeleteOIDCProvider(organizationID, providerID uuid.UUID) error {
	existing, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrProviderNotFound
	}
	if existing.Kind != KindOIDC {
		return invalidf("provider is not an OIDC provider")
	}
	return s.Store.DeleteProvider(organizationID, providerID)
}

// TestOIDCProvider validates the stored secret and fetches discovery/JWKS. It does not
// exchange a token or contact the token endpoint.
func (s *Service) TestOIDCProvider(ctx context.Context, organizationID, providerID uuid.UUID) (*OIDCTestResult, error) {
	provider, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderNotFound
	}
	if provider.Kind != KindOIDC {
		return nil, invalidf("provider is not an OIDC provider")
	}
	if err := s.validateProviderSecret(provider); err != nil {
		return nil, err
	}
	return s.testOIDC(ctx, provider)
}

type oidcDiscoveryDocument struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

func (s *Service) testOIDC(ctx context.Context, provider *models.OrganizationSSOProvider) (*OIDCTestResult, error) {
	document, err := s.fetchDiscovery(ctx, provider)
	if err != nil {
		return nil, err
	}
	var jwks struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := s.getJSON(ctx, document.JWKSURI, maxOIDCJWKSBytes, &jwks); err != nil {
		return nil, invalidf("OIDC JWKS fetch failed")
	}
	if len(jwks.Keys) == 0 {
		return nil, invalidf("OIDC JWKS contains no keys")
	}
	return &OIDCTestResult{
		Issuer:                document.Issuer,
		AuthorizationEndpoint: document.AuthorizationEndpoint,
		TokenEndpoint:         document.TokenEndpoint,
		JWKSURI:               document.JWKSURI,
		JWKSCount:             len(jwks.Keys),
	}, nil
}

// fetchDiscovery resolves and validates the provider discovery document. It is shared by
// the Test connection endpoint and the OIDC login/callback flow.
func (s *Service) fetchDiscovery(ctx context.Context, provider *models.OrganizationSSOProvider) (*oidcDiscoveryDocument, error) {
	discoveryURL := strings.TrimSpace(provider.OIDCDiscoveryURL)
	if discoveryURL == "" {
		discoveryURL = strings.TrimRight(provider.OIDCIssuer, "/") + "/.well-known/openid-configuration"
	}
	if err := validateOutboundURL(discoveryURL); err != nil {
		return nil, invalidf("invalid OIDC discovery URL")
	}
	var document oidcDiscoveryDocument
	if err := s.getJSON(ctx, discoveryURL, maxOIDCDiscoveryBytes, &document); err != nil {
		return nil, invalidf("OIDC discovery failed")
	}
	expectedIssuer := strings.TrimRight(strings.TrimSpace(provider.OIDCIssuer), "/")
	if expectedIssuer == "" || strings.TrimRight(strings.TrimSpace(document.Issuer), "/") != expectedIssuer {
		return nil, invalidf("OIDC discovery issuer does not match the configured issuer")
	}
	if err := validateOutboundURL(document.AuthorizationEndpoint); err != nil {
		return nil, invalidf("OIDC discovery returned an invalid authorization_endpoint")
	}
	if err := validateOutboundURL(document.TokenEndpoint); err != nil {
		return nil, invalidf("OIDC discovery returned an invalid token_endpoint")
	}
	if err := validateOutboundURL(document.JWKSURI); err != nil {
		return nil, invalidf("OIDC discovery returned an invalid jwks_uri")
	}
	document.Issuer = expectedIssuer
	return &document, nil
}

func (s *Service) getJSON(ctx context.Context, target string, limit int64, targetValue interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.outboundHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > limit {
		return errors.New("OIDC response is too large")
	}
	return json.Unmarshal(body, targetValue)
}

func validateOutboundURL(raw string) error {
	value := strings.TrimSpace(raw)
	if value == "" {
		return errors.New("empty URL")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" {
		return errors.New("invalid URL")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return errors.New("URL must use https (http is allowed only for loopback development)")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
