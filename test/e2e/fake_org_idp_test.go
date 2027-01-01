//go:build e2e

package e2e

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"html/template"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const fakeOIDCClientID = "e2e-admin-sso"

// fakeOrgIdP is a disposable organisation identity provider that speaks OIDC and SAML. It
// runs inside the test process, so no hosted IdP is needed. Every sign-in answers with the
// current subject and email.
type fakeOrgIdP struct {
	server *httptest.Server
	key    *rsa.PrivateKey
	cert   *x509.Certificate

	mu         sync.Mutex
	subject    string
	email      string
	audience   string // overrides the ID-token audience when set
	nonces     map[string]string
	spMetadata *saml.EntityDescriptor
}

// The page a browser sees at the IdP. Submitting it makes the IdP the initiator of the
// navigation back to the API, exactly like a real interactive sign-in.
var fakeIdPPage = template.Must(template.New("idp").Parse(`<!DOCTYPE html><title>Fake IdP</title>
<form id="idp" method="{{.Method}}" action="{{.Action}}">
{{range $name, $value := .Fields}}<input type="hidden" name="{{$name}}" value="{{$value}}">{{end}}
<button id="signin">Sign in</button></form>`))

func newFakeOrgIdP(t *testing.T) *fakeOrgIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "E2E organisation IdP"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeOrgIdP{key: key, cert: cert, nonces: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeFakeJSON(w, map[string]any{
			"issuer":                 idp.server.URL,
			"authorization_endpoint": idp.server.URL + "/authorize",
			"token_endpoint":         idp.server.URL + "/token",
			"jwks_uri":               idp.server.URL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeFakeJSON(w, map[string]any{"keys": []map[string]any{{
			"kty": "RSA", "kid": "e2e", "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/authorize", idp.authorize)
	mux.HandleFunc("/token", idp.token)
	mux.HandleFunc("/saml/sso", idp.samlSSO)
	idp.server = httptest.NewServer(mux)
	t.Cleanup(idp.server.Close)
	return idp
}

func writeFakeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (p *fakeOrgIdP) signInAs(subject, email string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.subject, p.email = subject, email
}

func (p *fakeOrgIdP) useAudience(audience string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.audience = audience
}

func (p *fakeOrgIdP) authorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("client_id") != fakeOIDCClientID || query.Get("state") == "" || query.Get("nonce") == "" ||
		query.Get("code_challenge") == "" || query.Get("code_challenge_method") != "S256" {
		http.Error(w, "authorization request lacks state, nonce or PKCE", http.StatusBadRequest)
		return
	}
	code := uuid.NewString()
	p.mu.Lock()
	p.nonces[code] = query.Get("nonce")
	p.mu.Unlock()
	_ = fakeIdPPage.Execute(w, map[string]any{
		"Method": "GET", "Action": query.Get("redirect_uri"),
		"Fields": map[string]string{"code": code, "state": query.Get("state")},
	})
}

func (p *fakeOrgIdP) token(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	nonce, known := p.nonces[r.FormValue("code")]
	delete(p.nonces, r.FormValue("code"))
	if !known || r.FormValue("code_verifier") == "" {
		http.Error(w, "invalid_grant", http.StatusBadRequest)
		return
	}
	audience := fakeOIDCClientID
	if p.audience != "" {
		audience = p.audience
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": p.server.URL, "aud": audience, "sub": p.subject, "nonce": nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
		"email": p.email, "email_verified": true,
	})
	token.Header["kid"] = "e2e"
	signed, err := token.SignedString(p.key)
	if err != nil {
		http.Error(w, "sign", http.StatusInternalServerError)
		return
	}
	writeFakeJSON(w, map[string]any{"access_token": "upstream", "token_type": "Bearer", "id_token": signed})
}

func (p *fakeOrgIdP) samlIdP() *saml.IdentityProvider {
	metadataURL, _ := url.Parse(p.server.URL + "/saml/metadata")
	ssoURL, _ := url.Parse(p.server.URL + "/saml/sso")
	return &saml.IdentityProvider{
		Key: p.key, Certificate: p.cert, MetadataURL: *metadataURL, SSOURL: *ssoURL,
		ServiceProviderProvider: p,
	}
}

func (p *fakeOrgIdP) samlMetadata(t *testing.T) string {
	t.Helper()
	raw, err := xml.Marshal(p.samlIdP().Metadata())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// GetServiceProvider implements saml.ServiceProviderProvider for the API's SP metadata.
func (p *fakeOrgIdP) GetServiceProvider(_ *http.Request, entityID string) (*saml.EntityDescriptor, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.spMetadata == nil || p.spMetadata.EntityID != entityID {
		return nil, os.ErrNotExist
	}
	return p.spMetadata, nil
}

func (p *fakeOrgIdP) samlSSO(w http.ResponseWriter, r *http.Request) {
	request, err := saml.NewIdpAuthnRequest(p.samlIdP(), r)
	if err == nil {
		err = request.Validate()
	}
	if err != nil {
		http.Error(w, "invalid AuthnRequest", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	session := &saml.Session{
		ID: uuid.NewString(), CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour),
		NameID: p.subject, NameIDFormat: string(saml.PersistentNameIDFormat),
		UserName: p.subject, UserEmail: p.email,
	}
	p.mu.Unlock()
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(request, session); err != nil {
		http.Error(w, "assertion", http.StatusInternalServerError)
		return
	}
	form, err := request.PostBinding()
	if err != nil {
		http.Error(w, "response", http.StatusInternalServerError)
		return
	}
	_ = fakeIdPPage.Execute(w, map[string]any{
		"Method": "POST", "Action": form.URL,
		"Fields": map[string]string{"SAMLResponse": form.SAMLResponse, "RelayState": form.RelayState},
	})
}

// trustSP registers the API's service-provider metadata at the IdP.
func (p *fakeOrgIdP) trustSP(metadata *saml.EntityDescriptor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spMetadata = metadata
}
