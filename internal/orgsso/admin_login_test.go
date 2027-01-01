package orgsso

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func testAdminProvider(
	t *testing.T,
	store *memStore,
	orgID uuid.UUID,
	idpURL string,
	kind string,
	name string,
) *models.OrganizationSSOProvider {
	t.Helper()
	cipher := testCipher(t)
	enc, version, err := cipher.Encrypt("client-secret")
	if err != nil {
		t.Fatal(err)
	}
	provider := &models.OrganizationSSOProvider{
		ID:                     uuid.New(),
		OrganizationID:         orgID,
		Kind:                   kind,
		Name:                   name,
		Enabled:                true,
		OIDCIssuer:             idpURL,
		OIDCDiscoveryURL:       idpURL + "/.well-known/openid-configuration",
		OIDCClientID:           "client-1",
		OIDCClientSecretEnc:    enc,
		OIDCClientSecretKeyVer: version,
		OIDCScopes:             encodeStrings([]string{"openid", "profile", "email"}),
		OIDCEmailClaim:         "email",
	}
	store.providers[provider.ID] = provider
	return provider
}

func TestAdminSSODiscoveryUsesVerifiedDomain(t *testing.T) {
	orgID := uuid.New()
	otherOrg := uuid.New()
	store := newMemStore()
	store.domains[uuid.New()] = &models.OrganizationDomain{
		ID: uuid.New(), OrganizationID: orgID, Domain: "example.com", VerifiedAt: timePtr(time.Now()),
	}
	store.domains[uuid.New()] = &models.OrganizationDomain{
		ID: uuid.New(), OrganizationID: otherOrg, Domain: "unverified.example",
	}
	testAdminProvider(t, store, orgID, "https://idp.example.test", KindOIDC, "Corp OIDC")
	testAdminProvider(t, store, orgID, "https://idp.example.test", KindSAML, "Corp SAML")
	disabled := testAdminProvider(t, store, orgID, "https://idp.example.test", KindOIDC, "Disabled")
	disabled.Enabled = false
	testAdminProvider(t, store, otherOrg, "https://idp.example.test", KindOIDC, "Other Org")
	service := &AdminLoginService{
		Config: NewService(store, testCipher(t)),
		State:  newMemStateStore(),
	}

	providers, err := service.DiscoverProviders("Alice@Example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 {
		t.Fatalf("providers=%d, want 2 (verified and enabled only): %+v", len(providers), providers)
	}
	for _, provider := range providers {
		if provider.OrganizationID != orgID || !provider.Enabled {
			t.Fatalf("unexpected discovered provider: %+v", provider)
		}
	}
	for _, email := range []string{"alice@unverified.example", "alice@unknown.example", "alice@other-org.example"} {
		providers, err := service.DiscoverProviders(email)
		if err != nil || len(providers) != 0 {
			t.Fatalf("DiscoverProviders(%q) = %d, %v; want none", email, len(providers), err)
		}
	}
}

func TestAdminOIDCStartAndComplete(t *testing.T) {
	orgID := uuid.New()
	store := verifiedDomainStore(orgID)
	idp := newFakeLoginOIDCServer(t)
	defer idp.server.Close()
	provider := testAdminProvider(t, store, orgID, idp.server.URL, KindOIDC, "Corp IdP")
	config := NewService(store, testCipher(t))
	config.PublicURL = "http://localhost:8080"
	service := &AdminLoginService{Config: config, State: newMemStateStore()}

	start, err := service.Start(context.Background(), provider.ID, AdminSSOPurposeLogin, "", "/gui/applications")
	if err != nil {
		t.Fatal(err)
	}
	if !IsAdminSSOState(start.StateNonce) || AdminSSOStatePurpose(start.StateNonce) != AdminSSOPurposeLogin {
		t.Fatalf("unexpected admin state token: %q", start.StateNonce)
	}
	authURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authURL.Query()
	if query.Get("state") != start.StateNonce || query.Get("code_challenge_method") != "S256" {
		t.Fatalf("unexpected authorization query: %v", query)
	}
	if query.Get("redirect_uri") != "http://localhost:8080/auth/sso/oidc/callback" {
		t.Fatalf("redirect_uri = %q", query.Get("redirect_uri"))
	}
	idp.expectedNonce = query.Get("nonce")
	identity, err := service.CompleteOIDC(context.Background(), query.Get("state"), "code-1", start.StateNonce)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Subject != "subject-1" || identity.ProviderID != provider.ID ||
		identity.OrganizationID != orgID || identity.Purpose != AdminSSOPurposeLogin ||
		identity.RedirectTo != "/gui/applications" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	if idp.lastCode != "code-1" || idp.lastVerifier == "" {
		t.Fatalf("token exchange code/verifier = %q/%q", idp.lastCode, idp.lastVerifier)
	}
	if _, err := service.CompleteOIDC(context.Background(), query.Get("state"), "code-1", start.StateNonce); err == nil {
		t.Fatal("replayed admin OIDC callback was accepted")
	}
}

func TestAdminOIDCLinkStartDoesNotRequireVerifiedDomain(t *testing.T) {
	orgID := uuid.New()
	store := newMemStore()
	idp := newFakeLoginOIDCServer(t)
	defer idp.server.Close()
	provider := testAdminProvider(t, store, orgID, idp.server.URL, KindOIDC, "Corp IdP")
	service := &AdminLoginService{Config: NewService(store, testCipher(t)), State: newMemStateStore()}

	if _, err := service.Start(context.Background(), provider.ID, AdminSSOPurposeLogin, "", "/gui/"); err == nil {
		t.Fatal("admin login started without a verified organisation domain")
	}
	adminID := uuid.NewString()
	start, err := service.Start(context.Background(), provider.ID, AdminSSOPurposeLink, adminID, "/gui/my-account")
	if err != nil {
		t.Fatalf("explicit link start without a verified domain: %v", err)
	}
	if AdminSSOStatePurpose(start.StateNonce) != AdminSSOPurposeLink {
		t.Fatalf("state purpose = %q, want link", AdminSSOStatePurpose(start.StateNonce))
	}
	authURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	idp.expectedNonce = authURL.Query().Get("nonce")
	identity, err := service.CompleteOIDC(context.Background(), start.StateNonce, "link-code", start.StateNonce)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Purpose != AdminSSOPurposeLink || identity.AdminID != adminID ||
		identity.RedirectTo != "/gui/my-account" {
		t.Fatalf("unexpected link identity: %+v", identity)
	}
}

func TestAdminOIDCCallbackRejectsDisabledProviderAndWrongNonce(t *testing.T) {
	orgID := uuid.New()
	store := verifiedDomainStore(orgID)
	idp := newFakeLoginOIDCServer(t)
	defer idp.server.Close()
	provider := testAdminProvider(t, store, orgID, idp.server.URL, KindOIDC, "Corp IdP")
	service := &AdminLoginService{Config: NewService(store, testCipher(t)), State: newMemStateStore()}

	start, err := service.Start(context.Background(), provider.ID, AdminSSOPurposeLogin, "", "/gui/")
	if err != nil {
		t.Fatal(err)
	}
	authURL, _ := url.Parse(start.AuthorizationURL)
	idp.expectedNonce = authURL.Query().Get("nonce")
	if _, err := service.CompleteOIDC(context.Background(), start.StateNonce, "code", "wrong-cookie"); err == nil {
		t.Fatal("wrong browser binding accepted")
	}

	start, err = service.Start(context.Background(), provider.ID, AdminSSOPurposeLogin, "", "/gui/")
	if err != nil {
		t.Fatal(err)
	}
	provider.Enabled = false
	if _, err := service.CompleteOIDC(context.Background(), start.StateNonce, "code", start.StateNonce); err == nil {
		t.Fatal("disabled provider accepted")
	}
}

func TestAdminSAMLStartAndComplete(t *testing.T) {
	setupLoginTestEnv()
	orgID := uuid.New()
	service := NewService(verifiedDomainStore(orgID), testCipher(t))
	service.PublicURL = "https://api.example.test"

	key, cert := testSAMLKeyPair(t)
	spProvider := &testSAMLSPProvider{}
	idp := &saml.IdentityProvider{
		Key:         key,
		Certificate: cert,
		MetadataURL: parseSAMLURL(t, "https://idp.example.test/metadata"),
		SSOURL:      parseSAMLURL(t, "https://idp.example.test/sso"),
		SessionProvider: &testSAMLSessionProvider{session: &saml.Session{
			ID: "session-id", UserName: "alice", UserEmail: "alice@example.com",
			NameID: "alice@example.com", NameIDFormat: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
			CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour),
		}},
		ServiceProviderProvider: spProvider,
		AssertionMaker:          saml.DefaultAssertionMaker{},
	}
	metadata, err := xml.Marshal(idp.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	provider, err := service.CreateSAMLProvider(orgID, SAMLProviderInput{
		Name: "Test SAML", Enabled: true, JITEnabled: true,
		AllowedEmailDomains: []string{"example.com"}, MetadataXML: string(metadata),
	})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := service.samlServiceProvider(provider)
	if err != nil {
		t.Fatal(err)
	}
	spProvider.metadata = sp.Metadata()

	adminLogin := &AdminLoginService{
		Config:      service,
		State:       newMemStateStore(),
		ReplayCache: &testSAMLReplayCache{seen: map[string]bool{}},
	}
	start, err := adminLogin.Start(context.Background(), provider.ID, AdminSSOPurposeLogin, "", "/gui/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(start.AuthorizationURL, "https://idp.example.test/sso?") {
		t.Fatalf("unexpected SAML authorization URL: %s", start.AuthorizationURL)
	}
	idpHTTPRequest, err := http.NewRequest(http.MethodGet, start.AuthorizationURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	idpRequest, err := saml.NewIdpAuthnRequest(idp, idpHTTPRequest)
	if err != nil {
		t.Fatal(err)
	}
	if err := idpRequest.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(idpRequest, &saml.Session{
		ID: "session-id", UserName: "alice", UserEmail: "alice@example.com",
		NameID: "alice@example.com", NameIDFormat: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
		CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := idpRequest.MakeAssertionEl(); err != nil {
		t.Fatal(err)
	}
	if err := idpRequest.MakeResponse(); err != nil {
		t.Fatal(err)
	}
	form, err := idpRequest.PostBinding()
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
	acsRequest, err := http.NewRequest(http.MethodPost, service.SAMLACSURL(provider.ID), strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	acsRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := acsRequest.ParseForm(); err != nil {
		t.Fatal(err)
	}
	identity, err := adminLogin.CompleteSAML(context.Background(), provider.ID, form.RelayState, start.StateNonce, acsRequest)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Subject != "alice@example.com" || identity.Email != "alice@example.com" ||
		identity.Purpose != AdminSSOPurposeLogin || identity.ProviderID != provider.ID {
		t.Fatalf("unexpected SAML identity: %+v", identity)
	}
	if _, err := adminLogin.CompleteSAML(context.Background(), provider.ID, form.RelayState, start.StateNonce, acsRequest); err == nil {
		t.Fatal("replayed admin SAML callback was accepted")
	}
}
