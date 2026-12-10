package authapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testAppID = "00000000-0000-0000-0000-000000000001"

// newTestClient starts a stub API and returns a client for it.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client, err := New(server.URL, testAppID)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client, server
}

// fakeJWT builds a token with an exp claim; the signature is irrelevant to the client.
func fakeJWT(expiry time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"exp": expiry.Unix(), "sub": "user-1"})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	return header + "." + payload + ".signature"
}

func TestNewValidatesInput(t *testing.T) {
	if _, err := New("not-a-url", testAppID); err == nil {
		t.Fatal("expected an error for a relative base URL")
	}
	if _, err := New("http://localhost:8080", ""); err == nil {
		t.Fatal("expected an error for a missing app ID")
	}
}

func TestRegisterSendsAppContext(t *testing.T) {
	var gotAppID, gotContentType string
	var body map[string]string

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/register" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		gotAppID = r.Header.Get("X-App-ID")
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	})

	if err := client.Register(context.Background(), "user@example.com", "Str0ng!Passw0rd"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if gotAppID != testAppID {
		t.Fatalf("X-App-ID: got %q", gotAppID)
	}
	if gotContentType != "application/json" {
		t.Fatalf("Content-Type: got %q", gotContentType)
	}
	if body["email"] != "user@example.com" {
		t.Fatalf("body: %v", body)
	}
}

func TestLoginStoresTokensAndExpiry(t *testing.T) {
	access := fakeJWT(time.Now().Add(time.Hour))

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"refresh-1"}`, access)
	})

	result, err := client.Login(context.Background(), "user@example.com", "Str0ng!Passw0rd")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if result.Challenge != nil {
		t.Fatalf("unexpected challenge: %+v", result.Challenge)
	}
	if result.Tokens == nil || result.Tokens.AccessToken != access {
		t.Fatalf("tokens: %+v", result.Tokens)
	}

	stored, ok := client.Tokens()
	if !ok || stored.AccessToken != access {
		t.Fatalf("tokens were not stored: %+v ok=%v", stored, ok)
	}
	if stored.ExpiresAt.IsZero() {
		t.Fatal("expected the exp claim to be parsed")
	}
}

func TestLoginReturnsChallengeOn202(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"requires_2fa":true,"temp_token":"temp-1","method":"totp","sms_recovery_available":true}`))
	})

	result, err := client.Login(context.Background(), "user@example.com", "Str0ng!Passw0rd")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if result.Tokens != nil {
		t.Fatalf("expected no tokens, got %+v", result.Tokens)
	}
	if result.Challenge == nil || result.Challenge.TempToken != "temp-1" || result.Challenge.Method != "totp" {
		t.Fatalf("challenge: %+v", result.Challenge)
	}
	if !result.Challenge.SMSRecoveryAvailable {
		t.Fatal("expected sms_recovery_available to be reported")
	}
	if _, ok := client.Tokens(); ok {
		t.Fatal("a challenge must not store tokens")
	}
}

func TestVerify2FALoginStoresTokens(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["temp_token"] != "temp-1" || body["code"] != "123456" {
			t.Errorf("body: %v", body)
		}
		_, _ = w.Write([]byte(`{"access_token":"access-2","refresh_token":"refresh-2"}`))
	})

	tokens, err := client.Verify2FALogin(context.Background(), "temp-1", "123456")
	if err != nil {
		t.Fatalf("Verify2FALogin: %v", err)
	}
	if tokens.AccessToken != "access-2" {
		t.Fatalf("tokens: %+v", tokens)
	}
	if stored, _ := client.Tokens(); stored.RefreshToken != "refresh-2" {
		t.Fatalf("stored: %+v", stored)
	}
}

func TestProfileRefreshesOnceOn401(t *testing.T) {
	var profileCalls int32
	access := fakeJWT(time.Now().Add(time.Hour))

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/profile":
			call := atomic.AddInt32(&profileCalls, 1)
			if call == 1 {
				if r.Header.Get("Authorization") != "Bearer old-access" {
					t.Errorf("first profile call auth: %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"token expired"}`))
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+access {
				t.Errorf("retry auth: %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"id":"u1","email":"user@example.com"}`))
		case "/refresh-token":
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"refresh-2"}`, access)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	client.SetTokens(Tokens{AccessToken: "old-access", RefreshToken: "refresh-1"})

	user, err := client.Profile(context.Background())
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if user.Email != "user@example.com" {
		t.Fatalf("user: %+v", user)
	}
	if calls := atomic.LoadInt32(&profileCalls); calls != 2 {
		t.Fatalf("expected one retry, got %d profile calls", calls)
	}
	stored, _ := client.Tokens()
	if stored.RefreshToken != "refresh-2" {
		t.Fatalf("tokens were not rotated: %+v", stored)
	}
}

func TestLogoutClearsTokens(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logout" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["refresh_token"] != "refresh-1" {
			t.Errorf("body: %v", body)
		}
		_, _ = w.Write([]byte(`{"message":"logged out"}`))
	})

	client.SetTokens(Tokens{AccessToken: "access-1", RefreshToken: "refresh-1"})
	if err := client.Logout(context.Background()); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, ok := client.Tokens(); ok {
		t.Fatal("logout must clear the token store")
	}
}

func TestRetryOnlyForIdempotentRequests(t *testing.T) {
	var getCalls, postCalls int32

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/verify-email":
			if atomic.AddInt32(&getCalls, 1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/register":
			atomic.AddInt32(&postCalls, 1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	if err := client.VerifyEmail(context.Background(), "token-1"); err != nil {
		t.Fatalf("VerifyEmail should succeed after a retry: %v", err)
	}
	if calls := atomic.LoadInt32(&getCalls); calls != 2 {
		t.Fatalf("expected one retry for the GET, got %d calls", calls)
	}

	err := client.Register(context.Background(), "user@example.com", "Str0ng!Passw0rd")
	if err == nil {
		t.Fatal("expected the POST to fail")
	}
	if calls := atomic.LoadInt32(&postCalls); calls != 1 {
		t.Fatalf("a POST must not be retried, got %d calls", calls)
	}
}

func TestAPIErrorCarriesStatusAndRequestID(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "req-42")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"email already registered"}`))
	})

	err := client.Register(context.Background(), "user@example.com", "Str0ng!Passw0rd")
	if !IsStatus(err, http.StatusConflict) {
		t.Fatalf("expected 409, got %v", err)
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if apiErr.Message != "email already registered" || apiErr.RequestID != "req-42" {
		t.Fatalf("api error: %+v", apiErr)
	}
	if !strings.Contains(apiErr.Error(), "req-42") {
		t.Fatalf("error string should name the request: %q", apiErr.Error())
	}
}

func TestOIDCDiscoveryAndAuthorizeURL(t *testing.T) {
	var sawAppID atomic.Bool
	var baseURL string

	client, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-App-ID") != "" {
			sawAppID.Store(true)
		}
		if !strings.HasPrefix(r.URL.Path, "/oidc/"+testAppID+"/") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = fmt.Fprintf(w, `{
			"issuer": %q,
			"authorization_endpoint": %q,
			"token_endpoint": %q,
			"userinfo_endpoint": %q,
			"jwks_uri": %q
		}`, baseURL, baseURL+"/oidc/authorize", baseURL+"/oidc/token", baseURL+"/oidc/userinfo", baseURL+"/oidc/jwks")
	})
	baseURL = server.URL

	config, err := client.OIDCDiscovery(context.Background())
	if err != nil {
		t.Fatalf("OIDCDiscovery: %v", err)
	}
	if sawAppID.Load() {
		t.Fatal("OIDC requests must not carry X-App-ID")
	}

	pkce, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	url, err := client.AuthorizationURL(config, AuthorizationRequest{
		ClientID:      "client-1",
		RedirectURI:   "https://app.example.com/callback",
		State:         "state-1",
		Nonce:         "nonce-1",
		CodeChallenge: pkce.Challenge,
	})
	if err != nil {
		t.Fatalf("AuthorizationURL: %v", err)
	}

	for _, want := range []string{
		"response_type=code",
		"client_id=client-1",
		"scope=openid+profile+email",
		"state=state-1",
		"nonce=nonce-1",
		"code_challenge_method=S256",
		"code_challenge=" + pkce.Challenge,
	} {
		if !strings.Contains(url, want) {
			t.Fatalf("authorize URL is missing %q: %s", want, url)
		}
	}
}

func TestOIDCExchangeCodeAndUserInfo(t *testing.T) {
	var form url.Values
	var bearer string

	client, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oidc/token":
			_ = r.ParseForm()
			form = r.PostForm
			_, _ = w.Write([]byte(`{"access_token":"oidc-access","id_token":"oidc-id","token_type":"Bearer","expires_in":3600}`))
		case "/oidc/userinfo":
			bearer = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"sub":"user-1","email":"user@example.com"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	config := &OIDCConfiguration{
		TokenEndpoint:    server.URL + "/oidc/token",
		UserInfoEndpoint: server.URL + "/oidc/userinfo",
	}

	tokens, err := client.ExchangeCode(context.Background(), config, "code-1", "https://app/cb", "verifier-1", "client-1", "")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if tokens.AccessToken != "oidc-access" {
		t.Fatalf("tokens: %+v", tokens)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("code_verifier") != "verifier-1" {
		t.Fatalf("form: %v", form)
	}

	claims, err := client.UserInfo(context.Background(), config, tokens.AccessToken)
	if err != nil {
		t.Fatalf("UserInfo: %v", err)
	}
	if claims["email"] != "user@example.com" {
		t.Fatalf("claims: %v", claims)
	}
	if bearer != "Bearer oidc-access" {
		t.Fatalf("userinfo bearer: %q", bearer)
	}
}

func TestJWKSCacheAndSigningKey(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	var jwksCalls int32
	encode := func(value *big.Int) string {
		return base64.RawURLEncoding.EncodeToString(value.Bytes())
	}
	exponent := base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1})

	client, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oidc/jwks" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		atomic.AddInt32(&jwksCalls, 1)
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"RSA","kid":"k1","alg":"RS256","use":"sig","n":%q,"e":%q}]}`,
			encode(privateKey.N), exponent)
	})

	config := &OIDCConfiguration{JWKSURI: server.URL + "/oidc/jwks"}

	key, err := client.SigningKey(context.Background(), config, "k1")
	if err != nil {
		t.Fatalf("SigningKey: %v", err)
	}
	if key.N.Cmp(privateKey.N) != 0 || key.E != privateKey.E {
		t.Fatal("the parsed key does not match the published one")
	}

	if _, err := client.SigningKey(context.Background(), config, "k1"); err != nil {
		t.Fatalf("SigningKey (cached): %v", err)
	}
	if calls := atomic.LoadInt32(&jwksCalls); calls != 1 {
		t.Fatalf("expected the key set to be cached, got %d fetches", calls)
	}

	if _, err := client.SigningKey(context.Background(), config, "unknown"); err == nil {
		t.Fatal("expected an error for an unknown kid")
	}
}
