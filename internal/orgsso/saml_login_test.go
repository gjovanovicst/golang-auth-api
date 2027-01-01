package orgsso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/xml"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type testSAMLSessionProvider struct {
	session *saml.Session
}

func (p *testSAMLSessionProvider) GetSession(http.ResponseWriter, *http.Request, *saml.IdpAuthnRequest) *saml.Session {
	return p.session
}

type testSAMLSPProvider struct {
	metadata *saml.EntityDescriptor
}

func (p *testSAMLSPProvider) GetServiceProvider(_ *http.Request, serviceProviderID string) (*saml.EntityDescriptor, error) {
	if p.metadata == nil || p.metadata.EntityID != serviceProviderID {
		return nil, os.ErrNotExist
	}
	return p.metadata, nil
}

// Test-only: production uses the shared Redis store and has no in-memory fallback.
type testSAMLReplayCache struct {
	seen map[string]bool
}

func (c *testSAMLReplayCache) Consume(assertionID string, _ time.Time) error {
	if c.seen[assertionID] {
		return saml.ErrAssertionReplayed
	}
	c.seen[assertionID] = true
	return nil
}

func testSAMLKeyPair(t *testing.T) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "Test SAML IdP"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, cert
}

func parseSAMLURL(t *testing.T, raw string) url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return *parsed
}

func TestSAMLStartAndACSCallback(t *testing.T) {
	setupLoginTestEnv()
	orgID := uuid.New()
	appID := uuid.New()
	userID := uuid.New()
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

	replayCache := &testSAMLReplayCache{seen: map[string]bool{}}
	login := &LoginService{
		Config: service, Users: fakeUserDirectory{orgID: orgID}, State: newMemStateStore(),
		ReplayCache: replayCache,
		ResolveIdentity: func(provider *models.OrganizationSSOProvider, appID uuid.UUID, email, subject string, claims map[string]interface{}) (uuid.UUID, error) {
			if email != "alice@example.com" || subject != "alice@example.com" {
				t.Fatalf("identity email=%q subject=%q", email, subject)
			}
			return userID, nil
		},
	}
	start, err := login.Start(context.Background(), appID, provider.ID, "http://localhost:5173/callback")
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
	if form.RelayState != start.StateNonce {
		t.Fatalf("RelayState=%q, want %q", form.RelayState, start.StateNonce)
	}
	values := url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
	acsRequest, err := http.NewRequest(http.MethodPost, service.SAMLACSURL(provider.ID), strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	acsRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	acsRequest.RemoteAddr = "192.0.2.1:1234"
	if err := acsRequest.ParseForm(); err != nil {
		t.Fatal(err)
	}
	result, err := login.CompleteSAML(context.Background(), provider.ID, form.RelayState, start.StateNonce, acsRequest)
	if err != nil {
		t.Fatal(err)
	}
	callback, err := url.Parse(result.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	if callback.Host != "localhost:5173" || callback.Query().Get("sso_code") == "" {
		t.Fatalf("unexpected callback URL: %s", result.RedirectURL)
	}
	// The state is single-use.
	if _, err := login.CompleteSAML(context.Background(), provider.ID, form.RelayState, start.StateNonce, acsRequest); err == nil {
		t.Fatal("replayed SAML callback was accepted")
	}
}
