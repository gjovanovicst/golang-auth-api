package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/golang-jwt/jwt/v5"
)

type adminSSOFakeOIDC struct {
	server        *httptest.Server
	key           *rsa.PrivateKey
	expectedNonce string
}

func newAdminSSOFakeOIDC(t *testing.T) *adminSSOFakeOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fake := &adminSSOFakeOIDC{key: key}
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
		claims := jwt.MapClaims{
			"iss":            fake.server.URL,
			"aud":            "client-1",
			"sub":            "subject-full",
			"exp":            time.Now().Add(5 * time.Minute).Unix(),
			"iat":            time.Now().Unix(),
			"nonce":          fake.expectedNonce,
			"email":          "alice@example.com",
			"email_verified": true,
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test-key"
		signed, err := token.SignedString(key)
		if err != nil {
			http.Error(w, "sign", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"access_token": "upstream", "token_type": "Bearer", "id_token": signed,
		})
	})
	fake.server = httptest.NewServer(mux)
	return fake
}

func adminSSOTestCipher(t *testing.T) *webhook.Cipher {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	cipher, err := webhook.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func TestAdminSSOFullOIDCFlow(t *testing.T) {
	db, handler, org, provider := setupAdminSSOIntegration(t)
	fake := newAdminSSOFakeOIDC(t)
	defer fake.server.Close()
	cipher := adminSSOTestCipher(t)
	handler.SSOService.Cipher = cipher

	encryptedSecret, version, err := cipher.Encrypt("client-secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(provider).Updates(map[string]interface{}{
		"oidc_issuer":                    fake.server.URL,
		"oidc_discovery_url":             fake.server.URL + "/.well-known/openid-configuration",
		"oidc_client_id":                 "client-1",
		"oidc_client_secret_enc":         encryptedSecret,
		"oidc_client_secret_key_version": version,
	}).Error; err != nil {
		t.Fatal(err)
	}
	verifiedAt := time.Now().UTC()
	if err := db.Create(&models.OrganizationDomain{
		OrganizationID: org.ID, Domain: "example.com", VerificationToken: "test-token", VerifiedAt: &verifiedAt,
	}).Error; err != nil {
		t.Fatal(err)
	}
	account, _ := createAdminSSOAccount(t, db, org.ID, "sso-full")

	c, linkRecorder := adminSSORequestContext(http.MethodPost, "/auth/sso/oidc/callback", "", nil, nil)
	handler.handleAdminSSOIdentity(c, orgsso.AdminSSOPurposeLink,
		adminSSOIdentity(provider, account.ID.String(), "subject-full", "alice@example.com", orgsso.AdminSSOPurposeLink, ""), nil)
	c.Writer.WriteHeaderNow()
	if linkRecorder.Header().Get("Location") != "/gui/my-account?sso_link=linked" {
		t.Fatalf("link location=%q", linkRecorder.Header().Get("Location"))
	}

	handler.AdminSSOLogin = orgsso.NewAdminLoginService(handler.SSOService, orgsso.NewRedisStateStore())
	start, err := handler.AdminSSOLogin.Start(context.Background(), provider.ID, orgsso.AdminSSOPurposeLogin, "", "/gui/applications")
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	fake.expectedNonce = authURL.Query().Get("nonce")

	c, callback := adminSSORequestContext(http.MethodGet, "/auth/sso/oidc/callback", "", nil, nil)
	handler.CompleteAdminOIDC(c, start.StateNonce, "code-full", start.StateNonce)
	c.Writer.WriteHeaderNow()
	if callback.Code != http.StatusFound || callback.Header().Get("Location") != "/gui/applications" {
		t.Fatalf("full OIDC callback: status=%d location=%q body=%s", callback.Code, callback.Header().Get("Location"), callback.Body.String())
	}
	if cookie := adminSessionFromRecorder(callback); cookie == nil || cookie.Value == "" {
		t.Fatal("full OIDC admin SSO did not create a normal admin session")
	}
}
