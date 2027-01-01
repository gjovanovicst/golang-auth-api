package orgsso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/social"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"golang.org/x/oauth2"
)

func setupLoginTestEnv() {
	viper.Set("JWT_SECRET", strings.Repeat("s", 48))
	viper.Set("ALLOWED_REDIRECT_DOMAINS", []string{"localhost:5173"})
}

type fakeUserDirectory struct {
	orgID uuid.UUID
}

func (f fakeUserDirectory) GetOrganizationIDForApp(string) (uuid.UUID, error) { return f.orgID, nil }
func (f fakeUserDirectory) CheckUserAppAccess(string, string, string) (bool, error) {
	return true, nil
}

// Test-only: production uses the shared Redis store and has no in-memory fallback.
type memStateStore struct {
	login    map[string]string
	exchange map[string]string
	expired  bool
}

func newMemStateStore() *memStateStore {
	return &memStateStore{login: map[string]string{}, exchange: map[string]string{}}
}

func (s *memStateStore) SaveLogin(nonce, payload string, _ time.Duration) error {
	s.login[nonce] = payload
	return nil
}
func (s *memStateStore) ConsumeLogin(nonce string) (string, error) {
	if s.expired {
		delete(s.login, nonce)
		return "", nil
	}
	value := s.login[nonce]
	delete(s.login, nonce)
	return value, nil
}
func (s *memStateStore) SaveExchange(code, payload string, _ time.Duration) error {
	s.exchange[code] = payload
	return nil
}
func (s *memStateStore) ConsumeExchange(code string) (string, error) {
	value := s.exchange[code]
	delete(s.exchange, code)
	return value, nil
}

type fakeLoginOIDCServer struct {
	server         *httptest.Server
	key            *rsa.PrivateKey
	expectedNonce  string
	lastVerifier   string
	lastCode       string
	audience       string
	issuerOverride string
	nonceOverride  string
	signKey        *rsa.PrivateKey
}

func newFakeLoginOIDCServer(t *testing.T) *fakeLoginOIDCServer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeLoginOIDCServer{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"issuer":                 fake.server.URL,
			"authorization_endpoint": fake.server.URL + "/authorize",
			"token_endpoint":         fake.server.URL + "/token",
			"jwks_uri":               fake.server.URL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		n := base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())
		e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"keys": []map[string]interface{}{{
				"kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256", "n": n, "e": e,
			}},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		fake.lastCode = r.Form.Get("code")
		fake.lastVerifier = r.Form.Get("code_verifier")
		w.Header().Set("Content-Type", "application/json")
		issuer := fake.server.URL
		if fake.issuerOverride != "" {
			issuer = fake.issuerOverride
		}
		audience := "client-1"
		if fake.audience != "" {
			audience = fake.audience
		}
		nonce := fake.expectedNonce
		if fake.nonceOverride != "" {
			nonce = fake.nonceOverride
		}
		claims := jwt.MapClaims{
			"iss":            issuer,
			"aud":            audience,
			"sub":            "subject-1",
			"exp":            time.Now().Add(5 * time.Minute).Unix(),
			"iat":            time.Now().Unix(),
			"nonce":          nonce,
			"email":          "Alice@Example.com",
			"email_verified": true,
			"name":           "Alice",
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test-key"
		signer := fake.key
		if fake.signKey != nil {
			signer = fake.signKey
		}
		signed, err := token.SignedString(signer)
		if err != nil {
			http.Error(w, "sign", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": "upstream-access", "token_type": "Bearer", "id_token": signed,
		})
	})
	fake.server = httptest.NewServer(mux)
	return fake
}

func TestOIDCLoginStartAndCallback(t *testing.T) {
	setupLoginTestEnv()
	orgID := uuid.New()
	appID := uuid.New()
	providerID := uuid.New()
	userID := uuid.New()
	store := verifiedDomainStore(orgID)
	cipher := testCipher(t)
	enc, version, err := cipher.Encrypt("client-secret")
	if err != nil {
		t.Fatal(err)
	}
	idp := newFakeLoginOIDCServer(t)
	defer idp.server.Close()
	provider := &models.OrganizationSSOProvider{
		ID: providerID, OrganizationID: orgID, Kind: KindOIDC, Name: "Corp IdP",
		Enabled: true, JITEnabled: true,
		AllowedEmailDomains: encodeStrings([]string{"example.com"}),
		OIDCIssuer:          idp.server.URL,
		OIDCDiscoveryURL:    idp.server.URL + "/.well-known/openid-configuration",
		OIDCClientID:        "client-1",
		OIDCClientSecretEnc: enc, OIDCClientSecretKeyVer: version,
		OIDCScopes: encodeStrings([]string{"openid", "profile", "email"}), OIDCEmailClaim: "email", OIDCGroupsClaim: "groups",
	}
	store.providers[providerID] = provider
	config := NewService(store, cipher)
	config.PublicURL = "http://localhost:8080"
	state := newMemStateStore()
	login := &LoginService{
		Config: config,
		Users:  fakeUserDirectory{orgID: orgID},
		State:  state,
		ResolveIdentity: func(*models.OrganizationSSOProvider, uuid.UUID, string, string, map[string]interface{}) (uuid.UUID, error) {
			return userID, nil
		},
	}
	result, err := login.Start(context.Background(), appID, providerID, "http://localhost:5173/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(result.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := authURL.Query()
	if query.Get("code_challenge_method") != "S256" || query.Get("redirect_uri") != "http://localhost:8080/auth/sso/oidc/callback" {
		t.Fatalf("unexpected authorization query: %v", query)
	}
	if query.Get("nonce") == "" || query.Get("state") == "" {
		t.Fatal("state/nonce missing from authorization URL")
	}
	decodedState, err := social.ParseOAuthState(query.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	if decodedState.Nonce != result.StateNonce {
		t.Fatalf("state nonce mismatch")
	}
	transactionJSON := state.login[result.StateNonce]
	if transactionJSON == "" {
		t.Fatal("login transaction not stored")
	}
	var transaction LoginTransaction
	if err := json.Unmarshal([]byte(transactionJSON), &transaction); err != nil {
		t.Fatal(err)
	}
	if transaction.CodeVerifier == "" || transaction.OIDCNonce != query.Get("nonce") {
		t.Fatalf("unexpected transaction: %+v", transaction)
	}
	if query.Get("code_challenge") != oauth2.S256ChallengeFromVerifier(transaction.CodeVerifier) {
		t.Fatal("PKCE challenge does not match the stored verifier")
	}
	idp.expectedNonce = query.Get("nonce")
	callback, err := login.Complete(context.Background(), query.Get("state"), "code-1", result.StateNonce)
	if err != nil {
		t.Fatal(err)
	}
	if idp.lastCode != "code-1" || idp.lastVerifier != transaction.CodeVerifier {
		t.Fatalf("token exchange did not send the expected code/verifier")
	}
	redirectURL, err := url.Parse(callback.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	exchangeCode := redirectURL.Query().Get("sso_code")
	if exchangeCode == "" {
		t.Fatal("redirect URL has no sso_code")
	}
	exchangeJSON := state.exchange[exchangeCode]
	var payload exchangePayload
	if err := json.Unmarshal([]byte(exchangeJSON), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.UserID != userID.String() || payload.AppID != appID.String() || payload.BrowserNonce != result.StateNonce {
		t.Fatalf("unexpected exchange payload: %+v", payload)
	}
	// Replaying the callback after the transaction was consumed must not create a new code.
	if _, err := login.Complete(context.Background(), query.Get("state"), "code-1", result.StateNonce); err == nil {
		t.Fatal("replayed callback accepted")
	}
}

func TestOIDCLoginRejectsWrongBrowserNonce(t *testing.T) {
	setupLoginTestEnv()
	orgID := uuid.New()
	store := verifiedDomainStore(orgID)
	config := NewService(store, testCipher(t))
	login := &LoginService{Config: config, Users: fakeUserDirectory{orgID: orgID}, State: newMemStateStore()}
	stateToken, _, err := social.NewOAuthState("http://localhost:5173/auth/callback", uuid.NewString(), social.FlowLogin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := login.Complete(context.Background(), stateToken, "code", "not-the-cookie"); err == nil {
		t.Fatal("wrong browser nonce accepted")
	}
}

func TestNormalizeEmail(t *testing.T) {
	email, domain, err := normalizeEmail(" Alice@Example.COM ")
	if err != nil || email != "alice@example.com" || domain != "example.com" {
		t.Fatalf("normalizeEmail=(%q,%q,%v)", email, domain, err)
	}
	for _, invalid := range []string{"", "alice", "alice@localhost", "a@b@example.com", "@example.com"} {
		if _, _, err := normalizeEmail(invalid); err == nil {
			t.Fatalf("normalizeEmail(%q) accepted", invalid)
		}
	}
}

func TestEmailVerifiedClaim(t *testing.T) {
	cases := []struct {
		name   string
		claims map[string]interface{}
		want   bool
	}{
		{"standard true", map[string]interface{}{"email_verified": true}, true},
		{"standard string", map[string]interface{}{"email_verified": "true"}, true},
		{"standard false", map[string]interface{}{"email_verified": false}, false},
		{"missing", map[string]interface{}{}, false},
		{"entra email claim", map[string]interface{}{"verified_primary_email": "alice@example.com"}, true},
		{"entra mismatched claim", map[string]interface{}{"verified_primary_email": "other@example.com"}, false},
		{"entra boolean", map[string]interface{}{"verified_primary_email": true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := emailVerifiedClaim(tc.claims, "alice@example.com"); got != tc.want {
				t.Fatalf("emailVerifiedClaim=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestEnterpriseSSORoutesRegister(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewHandler(nil)
	group := router.Group("/auth/sso")
	group.GET("/:app_id/providers", handler.Providers)
	group.GET("/:app_id/:provider_id/start", handler.Start)
	group.GET("/oidc/callback", handler.OIDCCallback)
	group.GET("/saml/metadata/:provider_id", handler.SAMLMetadata)
	group.POST("/saml/:provider_id/acs", handler.SAMLACS)
	group.POST("/exchange", handler.Exchange)
	if len(router.Routes()) != 6 {
		t.Fatalf("routes=%d, want 6", len(router.Routes()))
	}
}
