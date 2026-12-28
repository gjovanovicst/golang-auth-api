package orgsso

import (
	"context"
	"encoding/base64"
	"encoding/json"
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

type samlSecurityFixture struct {
	service    *Service
	provider   *models.OrganizationSSOProvider
	login      *LoginService
	idp        *saml.IdentityProvider
	spProvider *testSAMLSPProvider
	state      *memStateStore
	appID      uuid.UUID
	orgID      uuid.UUID
}

func newSAMLSecurityFixture(t *testing.T) *samlSecurityFixture {
	t.Helper()
	setupLoginTestEnv()
	orgID := uuid.New()
	appID := uuid.New()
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
	state := newMemStateStore()
	login := &LoginService{
		Config: service, Users: fakeUserDirectory{orgID: orgID}, State: state,
		ReplayCache: &testSAMLReplayCache{seen: map[string]bool{}},
		ResolveIdentity: func(*models.OrganizationSSOProvider, uuid.UUID, string, string, map[string]interface{}) (uuid.UUID, error) {
			return uuid.New(), nil
		},
	}
	return &samlSecurityFixture{
		service: service, provider: provider, login: login, idp: idp,
		spProvider: spProvider, state: state, appID: appID, orgID: orgID,
	}
}

func (f *samlSecurityFixture) start(t *testing.T) *StartResult {
	t.Helper()
	start, err := f.login.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func (f *samlSecurityFixture) response(t *testing.T, start *StartResult) saml.IdpAuthnRequestForm {
	t.Helper()
	idpRequestHTTP, err := http.NewRequest(http.MethodGet, start.AuthorizationURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	idpRequest, err := saml.NewIdpAuthnRequest(f.idp, idpRequestHTTP)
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
	return form
}

func (f *samlSecurityFixture) acsRequest(t *testing.T, form saml.IdpAuthnRequestForm) *http.Request {
	t.Helper()
	values := url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
	request, err := http.NewRequest(http.MethodPost, f.service.SAMLACSURL(f.provider.ID), strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.RemoteAddr = "192.0.2.1:1234"
	if err := request.ParseForm(); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestSAMLSecurityMatrixRejectsTampering(t *testing.T) {
	t.Run("tampered signed response", func(t *testing.T) {
		f := newSAMLSecurityFixture(t)
		start := f.start(t)
		form := f.response(t, start)
		decoded, err := base64.StdEncoding.DecodeString(form.SAMLResponse)
		if err != nil {
			t.Fatal(err)
		}
		// Rewriting the assertion after signing must invalidate the XML signature.
		tampered := strings.Replace(string(decoded), "alice@example.com", "mallory@example.com", 1)
		if tampered == string(decoded) {
			t.Fatal("test fixture did not contain the expected subject")
		}
		form.SAMLResponse = base64.StdEncoding.EncodeToString([]byte(tampered))
		if _, err := f.login.CompleteSAML(context.Background(), f.provider.ID, form.RelayState, start.StateNonce, f.acsRequest(t, form)); err == nil {
			t.Fatal("tampered SAML response was accepted")
		}
	})
	t.Run("wrong provider", func(t *testing.T) {
		f := newSAMLSecurityFixture(t)
		start := f.start(t)
		form := f.response(t, start)
		request := f.acsRequest(t, form)
		if _, err := f.login.CompleteSAML(context.Background(), uuid.New(), form.RelayState, start.StateNonce, request); err == nil {
			t.Fatal("SAML callback for another provider was accepted")
		}
	})
	t.Run("expired state", func(t *testing.T) {
		f := newSAMLSecurityFixture(t)
		start := f.start(t)
		form := f.response(t, start)
		f.state.expired = true
		if _, err := f.login.CompleteSAML(context.Background(), f.provider.ID, form.RelayState, start.StateNonce, f.acsRequest(t, form)); err == nil {
			t.Fatal("expired SAML state was accepted")
		}
	})
	t.Run("wrong browser nonce", func(t *testing.T) {
		f := newSAMLSecurityFixture(t)
		start := f.start(t)
		form := f.response(t, start)
		if _, err := f.login.CompleteSAML(context.Background(), f.provider.ID, form.RelayState, "wrong-browser", f.acsRequest(t, form)); err == nil {
			t.Fatal("SAML callback with the wrong browser nonce was accepted")
		}
	})
	t.Run("provider disabled", func(t *testing.T) {
		f := newSAMLSecurityFixture(t)
		start := f.start(t)
		form := f.response(t, start)
		f.provider.Enabled = false
		if _, err := f.login.CompleteSAML(context.Background(), f.provider.ID, form.RelayState, start.StateNonce, f.acsRequest(t, form)); err == nil {
			t.Fatal("disabled SAML provider accepted a callback")
		}
	})
}

func TestSAMLAssertionReplayCacheRejectsReuse(t *testing.T) {
	f := newSAMLSecurityFixture(t)
	start := f.start(t)
	form := f.response(t, start)
	var transaction samlLoginTransaction
	if err := json.Unmarshal([]byte(f.state.login[start.StateNonce]), &transaction); err != nil {
		t.Fatal(err)
	}
	sp, err := f.service.samlServiceProvider(f.provider)
	if err != nil {
		t.Fatal(err)
	}
	cache := &testSAMLReplayCache{seen: map[string]bool{}}
	sp.ReplayCache = cache
	request := f.acsRequest(t, form)
	if _, err := sp.ParseResponse(request, []string{transaction.RequestID}); err != nil {
		t.Fatalf("first signed assertion was rejected: %v", err)
	}
	secondRequest := f.acsRequest(t, form)
	if _, err := sp.ParseResponse(secondRequest, []string{transaction.RequestID}); err == nil {
		t.Fatal("replayed SAML assertion was accepted by the replay cache")
	}
}
