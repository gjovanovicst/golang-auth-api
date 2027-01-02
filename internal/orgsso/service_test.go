package orgsso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memStore struct {
	domains   map[uuid.UUID]*models.OrganizationDomain
	providers map[uuid.UUID]*models.OrganizationSSOProvider
	policies  map[uuid.UUID]*models.OrganizationSSOPolicy
	brandings map[uuid.UUID]*models.OrganizationSSOBranding
	orgNames  map[uuid.UUID]string
	appOrgs   map[uuid.UUID]uuid.UUID
	teamOrgs  map[uuid.UUID]uuid.UUID
}

func newMemStore() *memStore {
	return &memStore{
		domains:   map[uuid.UUID]*models.OrganizationDomain{},
		providers: map[uuid.UUID]*models.OrganizationSSOProvider{},
		policies:  map[uuid.UUID]*models.OrganizationSSOPolicy{},
		brandings: map[uuid.UUID]*models.OrganizationSSOBranding{},
		orgNames:  map[uuid.UUID]string{},
		appOrgs:   map[uuid.UUID]uuid.UUID{},
		teamOrgs:  map[uuid.UUID]uuid.UUID{},
	}
}

func (s *memStore) ListDomains(org uuid.UUID) ([]models.OrganizationDomain, error) {
	var out []models.OrganizationDomain
	for _, d := range s.domains {
		if d.OrganizationID == org {
			out = append(out, *d)
		}
	}
	return out, nil
}

func (s *memStore) GetDomain(org, id uuid.UUID) (*models.OrganizationDomain, error) {
	d := s.domains[id]
	if d == nil || d.OrganizationID != org {
		return nil, nil
	}
	copy := *d
	return &copy, nil
}

func (s *memStore) CreateDomain(d *models.OrganizationDomain) error {
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	s.domains[d.ID] = d
	return nil
}

func (s *memStore) MarkDomainVerified(id uuid.UUID, at time.Time) error {
	if d := s.domains[id]; d != nil {
		d.VerifiedAt = &at
	}
	return nil
}

func (s *memStore) DeleteDomain(org, id uuid.UUID) error {
	if d := s.domains[id]; d != nil && d.OrganizationID == org {
		delete(s.domains, id)
	}
	return nil
}

func (s *memStore) DomainExists(domain string) (bool, error) {
	for _, d := range s.domains {
		if d.Domain == domain {
			return true, nil
		}
	}
	return false, nil
}

func (s *memStore) VerifiedDomains(org uuid.UUID) ([]string, error) {
	var out []string
	for _, d := range s.domains {
		if d.OrganizationID == org && d.VerifiedAt != nil {
			out = append(out, d.Domain)
		}
	}
	return out, nil
}

func (s *memStore) IsVerifiedDomain(org uuid.UUID, domain string) (bool, error) {
	for _, d := range s.domains {
		if d.OrganizationID == org && d.Domain == domain && d.VerifiedAt != nil {
			return true, nil
		}
	}
	return false, nil
}

func (s *memStore) OrganizationIDForVerifiedDomain(domain string) (uuid.UUID, error) {
	for _, d := range s.domains {
		if d.Domain == domain && d.VerifiedAt != nil {
			return d.OrganizationID, nil
		}
	}
	return uuid.Nil, gorm.ErrRecordNotFound
}

func (s *memStore) GetBranding(org uuid.UUID) (*models.OrganizationSSOBranding, error) {
	branding := s.brandings[org]
	if branding == nil {
		return nil, nil
	}
	copied := *branding
	return &copied, nil
}

func (s *memStore) UpsertBranding(branding *models.OrganizationSSOBranding) error {
	copied := *branding
	s.brandings[branding.OrganizationID] = &copied
	return nil
}

func (s *memStore) DeleteBranding(org uuid.UUID) error {
	delete(s.brandings, org)
	return nil
}

func (s *memStore) OrganizationName(org uuid.UUID) (string, error) {
	name, ok := s.orgNames[org]
	if !ok {
		return "", gorm.ErrRecordNotFound
	}
	return name, nil
}

func (s *memStore) ListProviders(org uuid.UUID) ([]models.OrganizationSSOProvider, error) {
	var out []models.OrganizationSSOProvider
	for _, p := range s.providers {
		if p.OrganizationID == org {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (s *memStore) GetProvider(org, id uuid.UUID) (*models.OrganizationSSOProvider, error) {
	p := s.providers[id]
	if p == nil || p.OrganizationID != org {
		return nil, nil
	}
	copy := *p
	return &copy, nil
}

func (s *memStore) GetProviderByID(id uuid.UUID) (*models.OrganizationSSOProvider, error) {
	p := s.providers[id]
	if p == nil {
		return nil, nil
	}
	copy := *p
	return &copy, nil
}

func (s *memStore) CreateProvider(p *models.OrganizationSSOProvider) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	s.providers[p.ID] = p
	return nil
}

func (s *memStore) UpdateProvider(p *models.OrganizationSSOProvider) error {
	if existing := s.providers[p.ID]; existing != nil && existing.OrganizationID == p.OrganizationID {
		s.providers[p.ID] = p
	}
	return nil
}

func (s *memStore) DeleteProvider(org, id uuid.UUID) error {
	if p := s.providers[id]; p != nil && p.OrganizationID == org {
		delete(s.providers, id)
	}
	return nil
}

func (s *memStore) DistinctProviderSecretKeyVersions() ([]int16, error) {
	seen := map[int16]bool{}
	var versions []int16
	for _, provider := range s.providers {
		if len(provider.OIDCClientSecretEnc) == 0 || seen[provider.OIDCClientSecretKeyVer] {
			continue
		}
		seen[provider.OIDCClientSecretKeyVer] = true
		versions = append(versions, provider.OIDCClientSecretKeyVer)
	}
	return versions, nil
}

func (s *memStore) ListProvidersBySecretKeyVersion(version int16) ([]models.OrganizationSSOProvider, error) {
	var providers []models.OrganizationSSOProvider
	for _, provider := range s.providers {
		if len(provider.OIDCClientSecretEnc) > 0 && provider.OIDCClientSecretKeyVer == version {
			providers = append(providers, *provider)
		}
	}
	return providers, nil
}

func (s *memStore) UpdateProviderSecretEncryption(providerID uuid.UUID, ciphertext []byte, version int16) error {
	if provider := s.providers[providerID]; provider != nil {
		provider.OIDCClientSecretEnc = ciphertext
		provider.OIDCClientSecretKeyVer = version
	}
	return nil
}

func (s *memStore) OrganizationIDForApp(appID uuid.UUID) (uuid.UUID, error) {
	org, ok := s.appOrgs[appID]
	if !ok {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return org, nil
}

func (s *memStore) AppBelongsToOrganization(org, appID uuid.UUID) (bool, error) {
	return s.appOrgs[appID] == org, nil
}

func (s *memStore) ListPolicies(org uuid.UUID) ([]models.OrganizationSSOPolicy, error) {
	var out []models.OrganizationSSOPolicy
	for _, policy := range s.policies {
		if policy.OrganizationID == org {
			out = append(out, *policy)
		}
	}
	return out, nil
}

func (s *memStore) UpsertPolicy(policy *models.OrganizationSSOPolicy) error {
	for _, existing := range s.policies {
		sameApp := existing.AppID == nil && policy.AppID == nil
		if existing.AppID != nil && policy.AppID != nil {
			sameApp = *existing.AppID == *policy.AppID
		}
		if existing.OrganizationID == policy.OrganizationID && sameApp {
			existing.Mode = policy.Mode
			policy.ID = existing.ID
			policy.CreatedAt = existing.CreatedAt
			policy.UpdatedAt = existing.UpdatedAt
			return nil
		}
	}
	if policy.ID == uuid.Nil {
		policy.ID = uuid.New()
	}
	copy := *policy
	s.policies[copy.ID] = &copy
	policy.CreatedAt = time.Now().UTC()
	policy.UpdatedAt = policy.CreatedAt
	return nil
}

func (s *memStore) DeletePolicy(org, id uuid.UUID) error {
	if policy := s.policies[id]; policy != nil && policy.OrganizationID == org {
		delete(s.policies, id)
		return nil
	}
	return ErrPolicyNotFound
}

func (s *memStore) TeamBelongsToOrganization(org, team uuid.UUID) (bool, error) {
	return s.teamOrgs[team] == org, nil
}

func testCipher(t *testing.T) *webhook.Cipher {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	cipher, err := webhook.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func verifiedDomainStore(org uuid.UUID) *memStore {
	store := newMemStore()
	store.domains[uuid.New()] = &models.OrganizationDomain{
		ID: uuid.New(), OrganizationID: org, Domain: "example.com", VerifiedAt: timePtr(time.Now()),
	}
	return store
}

func timePtr(t time.Time) *time.Time { return &t }

func fakeOIDCServer(t *testing.T, issuerOverride string) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		issuer := server.URL
		if issuerOverride != "" {
			issuer = issuerOverride
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"issuer":                 issuer,
			"authorization_endpoint": server.URL + "/authorize",
			"token_endpoint":         server.URL + "/token",
			"jwks_uri":               server.URL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"keys": []map[string]interface{}{{"kty": "RSA", "kid": "test-key"}},
		})
	})
	server = httptest.NewServer(mux)
	return server
}

func TestNormalizeDomain(t *testing.T) {
	for input, want := range map[string]string{
		"Example.COM.":    "example.com",
		"@example.com":    "example.com",
		"sub.example.com": "sub.example.com",
	} {
		got, err := NormalizeDomain(input)
		if err != nil || got != want {
			t.Fatalf("NormalizeDomain(%q)=(%q,%v), want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "localhost", "http://example.com", "example.com:443", "user@example.com", "*.example.com", "example..com", "-example.com"} {
		if _, err := NormalizeDomain(input); err == nil {
			t.Fatalf("NormalizeDomain(%q) unexpectedly accepted", input)
		}
	}
}

func TestDomainClaimAndVerification(t *testing.T) {
	org := uuid.New()
	store := newMemStore()
	service := NewService(store, testCipher(t))
	domain, err := service.CreateDomain(org, "Example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateDomain(org, "example.com"); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("duplicate domain error=%v", err)
	}
	service.LookupTXT = func(_ context.Context, name string) ([]string, error) {
		if name != "_authapi-verify.example.com" {
			t.Fatalf("lookup name=%q", name)
		}
		return []string{"authapi-domain-verification=" + domain.VerificationToken}, nil
	}
	verified, err := service.VerifyDomain(context.Background(), org, domain.ID)
	if err != nil {
		t.Fatal(err)
	}
	if verified.VerifiedAt == nil {
		t.Fatal("domain not marked verified")
	}
	// A second organisation cannot claim the same verified domain.
	if _, err := service.CreateDomain(uuid.New(), "example.com"); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("cross-org duplicate domain error=%v", err)
	}
}

func TestOIDCProviderCreationEncryptsSecretAndTestsDiscovery(t *testing.T) {
	org := uuid.New()
	store := verifiedDomainStore(org)
	server := fakeOIDCServer(t, "")
	defer server.Close()
	service := NewService(store, testCipher(t))
	provider, err := service.CreateOIDCProvider(context.Background(), org, OIDCProviderInput{
		Name: "Corp IdP", Enabled: true, JITEnabled: true,
		AllowedEmailDomains: []string{"example.com"},
		Issuer:              server.URL, ClientID: "client-1", ClientSecret: "super-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(provider.OIDCClientSecretEnc, []byte("super-secret")) {
		t.Fatal("client secret stored in plaintext")
	}
	if provider.OIDCClientSecretEnc == nil || provider.OIDCClientSecretKeyVer == 0 {
		t.Fatal("client secret missing or no key version")
	}
	plaintext, err := service.Cipher.Decrypt(provider.OIDCClientSecretEnc, provider.OIDCClientSecretKeyVer)
	if err != nil || plaintext != "super-secret" {
		t.Fatalf("decrypt=(%q,%v)", plaintext, err)
	}
	result, err := service.TestOIDCProvider(context.Background(), org, provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.JWKSCount != 1 || result.Issuer != server.URL {
		t.Fatalf("unexpected test result: %+v", result)
	}
	if len(provider.OIDCScopes) == 0 {
		t.Fatal("default scopes missing")
	}
}

func TestOIDCProviderRejectsUnverifiedDomainAndIssuerMismatch(t *testing.T) {
	org := uuid.New()
	store := verifiedDomainStore(org)
	service := NewService(store, testCipher(t))
	// Disabled provider with an unverified domain must be rejected.
	_, err := service.CreateOIDCProvider(context.Background(), org, OIDCProviderInput{
		Name: "Bad Domain", AllowedEmailDomains: []string{"other.example"}, Issuer: "https://idp.example/.well-known/openid-configuration",
		ClientID: "client", ClientSecret: "secret",
	})
	if err == nil {
		t.Fatal("unverified allowed domain accepted")
	}
	server := fakeOIDCServer(t, "https://wrong-issuer.example")
	defer server.Close()
	_, err = service.CreateOIDCProvider(context.Background(), org, OIDCProviderInput{
		Name: "Mismatch", Enabled: true, Issuer: server.URL, ClientID: "client", ClientSecret: "secret",
	})
	if err == nil {
		t.Fatal("issuer mismatch accepted")
	}
}

func TestOutboundURLValidation(t *testing.T) {
	for _, valid := range []string{"https://idp.example", "https://idp.example/path", "http://localhost:8080", "http://127.0.0.1:9000"} {
		if err := validateOutboundURL(valid); err != nil {
			t.Fatalf("validateOutboundURL(%q) rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "http://idp.example", "https://user:pass@idp.example", "https://idp.example?x=1", "https://idp.example#frag", "ftp://idp.example"} {
		if err := validateOutboundURL(invalid); err == nil {
			t.Fatalf("validateOutboundURL(%q) accepted", invalid)
		}
	}
}

func TestUpdateKeepsStoredSecretWhenEmpty(t *testing.T) {
	org := uuid.New()
	store := verifiedDomainStore(org)
	service := NewService(store, testCipher(t))
	provider, err := service.CreateOIDCProvider(context.Background(), org, OIDCProviderInput{
		Name: "Initial", Issuer: "https://idp.example", ClientID: "client", ClientSecret: "secret-one",
	})
	if err != nil {
		t.Fatal(err)
	}
	oldCiphertext := append([]byte(nil), provider.OIDCClientSecretEnc...)
	updated, err := service.UpdateOIDCProvider(context.Background(), org, provider.ID, OIDCProviderInput{
		Name: "Renamed", Issuer: "https://idp.example", ClientID: "client-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(updated.OIDCClientSecretEnc, oldCiphertext) {
		t.Fatal("empty update secret replaced stored ciphertext")
	}
	if updated.Name != "Renamed" || updated.OIDCClientID != "client-2" {
		t.Fatalf("update not applied: %+v", updated)
	}
	plaintext, err := service.Cipher.Decrypt(updated.OIDCClientSecretEnc, updated.OIDCClientSecretKeyVer)
	if err != nil || plaintext != "secret-one" {
		t.Fatalf("stored secret changed: (%q,%v)", plaintext, err)
	}
}

func TestDisabledOIDCProviderCreationDoesNotNeedDiscovery(t *testing.T) {
	org := uuid.New()
	store := verifiedDomainStore(org)
	service := NewService(store, testCipher(t))
	provider, err := service.CreateOIDCProvider(context.Background(), org, OIDCProviderInput{
		Name: "Draft", Issuer: "https://idp.example", ClientID: "client", ClientSecret: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Enabled {
		t.Fatal("draft provider enabled")
	}
}

func TestDuplicateProviderNameReturnsConflictAcrossOIDCAndSAML(t *testing.T) {
	org1 := uuid.New()
	org2 := uuid.New()
	store := newMemStore()
	service := NewService(store, testCipher(t))
	metadata := testSAMLMetadataXML("https://idp.example.test/entity", "https://idp.example.test/sso", testSAMLCertificate(t))

	firstOIDC, err := service.CreateOIDCProvider(context.Background(), org1, OIDCProviderInput{
		Name: "Corp SSO", Issuer: "https://idp.example", ClientID: "client-1", ClientSecret: "secret-1",
	})
	if err != nil {
		t.Fatalf("create first OIDC provider: %v", err)
	}

	// Duplicate OIDC create in the same organization returns ErrProviderNameTaken.
	if _, err := service.CreateOIDCProvider(context.Background(), org1, OIDCProviderInput{
		Name: "Corp SSO", Issuer: "https://idp2.example", ClientID: "client-2", ClientSecret: "secret-2",
	}); !errors.Is(err, ErrProviderNameTaken) {
		t.Fatalf("duplicate OIDC create err = %v, want ErrProviderNameTaken", err)
	}

	// Duplicate SAML create colliding with an existing OIDC name in the same org returns ErrProviderNameTaken.
	if _, err := service.CreateSAMLProvider(org1, SAMLProviderInput{
		Name: "Corp SSO", MetadataXML: metadata,
	}); !errors.Is(err, ErrProviderNameTaken) {
		t.Fatalf("duplicate SAML create err = %v, want ErrProviderNameTaken", err)
	}

	// Same name in another organization succeeds for both OIDC and SAML.
	if _, err := service.CreateOIDCProvider(context.Background(), org2, OIDCProviderInput{
		Name: "Corp SSO", Issuer: "https://idp.example", ClientID: "client-org2", ClientSecret: "secret-org2",
	}); err != nil {
		t.Fatalf("same OIDC provider name in another org failed: %v", err)
	}

	secondSAML, err := service.CreateSAMLProvider(org1, SAMLProviderInput{
		Name: "Secondary SAML", MetadataXML: metadata,
	})
	if err != nil {
		t.Fatalf("create second SAML provider: %v", err)
	}

	// Renaming SAML provider to an existing name in the same org returns ErrProviderNameTaken.
	if _, err := service.UpdateSAMLProvider(org1, secondSAML.ID, SAMLProviderInput{
		Name: "Corp SSO", MetadataXML: metadata,
	}); !errors.Is(err, ErrProviderNameTaken) {
		t.Fatalf("rename SAML to duplicate name err = %v, want ErrProviderNameTaken", err)
	}

	// Renaming OIDC provider to an existing name in the same org returns ErrProviderNameTaken.
	if _, err := service.UpdateOIDCProvider(context.Background(), org1, firstOIDC.ID, OIDCProviderInput{
		Name: "Secondary SAML", Issuer: "https://idp.example", ClientID: "client-1",
	}); !errors.Is(err, ErrProviderNameTaken) {
		t.Fatalf("rename OIDC to duplicate name err = %v, want ErrProviderNameTaken", err)
	}

	// Updating a provider while keeping its own name succeeds.
	if _, err := service.UpdateOIDCProvider(context.Background(), org1, firstOIDC.ID, OIDCProviderInput{
		Name: "Corp SSO", Issuer: "https://idp.example", ClientID: "client-1-updated",
	}); err != nil {
		t.Fatalf("update keeping same OIDC name failed: %v", err)
	}
	if _, err := service.UpdateSAMLProvider(org1, secondSAML.ID, SAMLProviderInput{
		Name: "Secondary SAML", MetadataXML: metadata,
	}); err != nil {
		t.Fatalf("update keeping same SAML name failed: %v", err)
	}
}

func TestTranslateProviderWriteError(t *testing.T) {
	for _, err := range []error{
		gorm.ErrDuplicatedKey,
		errors.New(`ERROR: duplicate key value violates unique constraint "uq_organization_sso_provider_org_name" (SQLSTATE 23505)`),
		errors.New(`UNIQUE constraint failed: organization_sso_providers.organization_id, organization_sso_providers.name`),
	} {
		got := translateProviderWriteError(err)
		if !errors.Is(got, ErrProviderNameTaken) {
			t.Fatalf("translateProviderWriteError(%v) = %v, want ErrProviderNameTaken", err, got)
		}
	}

	other := errors.New("connection refused")
	if got := translateProviderWriteError(other); !errors.Is(got, other) {
		t.Fatalf("translateProviderWriteError(non-unique) = %v, want %v", got, other)
	}
}
