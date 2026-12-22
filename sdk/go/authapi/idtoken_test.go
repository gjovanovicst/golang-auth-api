package authapi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const testIssuer = "https://auth.example.test"

func generateTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return key
}

func testJWK(t *testing.T, key *rsa.PrivateKey, kid string) JWK {
	t.Helper()
	return JWK{
		Kty: "RSA",
		Kid: kid,
		Alg: "RS256",
		Use: "sig",
		N:   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
	}
}

func signTestIDToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header := map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(payloadJSON)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func validClaims(now time.Time) map[string]any {
	return map[string]any{
		"iss":            testIssuer,
		"sub":            "user-123",
		"aud":            "client-1",
		"exp":            now.Add(5 * time.Minute).Unix(),
		"iat":            now.Add(-time.Minute).Unix(),
		"nonce":          "nonce-1",
		"email":          "user@example.com",
		"email_verified": true,
		"name":           "Test User",
		"auth_time":      now.Add(-2 * time.Minute).Unix(),
	}
}

func TestVerifyIDTokenValid(t *testing.T) {
	key := generateTestKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []JWK{testJWK(t, key, "k1")}})
	}))
	defer server.Close()

	client, err := New(server.URL, "app-1")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}
	token := signTestIDToken(t, key, "k1", validClaims(time.Now()))

	claims, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{
		ClientID: "client-1",
		Nonce:    "nonce-1",
	})
	if err != nil {
		t.Fatalf("VerifyIDToken: %v", err)
	}
	if claims.Subject != "user-123" || claims.Email != "user@example.com" || !claims.EmailVerified || claims.Name != "Test User" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if !claims.Audience.Contains("client-1") {
		t.Fatalf("audience not parsed: %+v", claims.Audience)
	}
}

func TestVerifyIDTokenAudienceArray(t *testing.T) {
	key := generateTestKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []JWK{testJWK(t, key, "k1")}})
	}))
	defer server.Close()

	client, _ := New(server.URL, "app-1")
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}
	claims := validClaims(time.Now())
	claims["aud"] = []string{"other-client", "client-1"}

	if _, err := client.VerifyIDToken(context.Background(), config, signTestIDToken(t, key, "k1", claims), VerifyOptions{ClientID: "client-1"}); err != nil {
		t.Fatalf("audience array should be accepted: %v", err)
	}
}

func TestVerifyIDTokenRejects(t *testing.T) {
	key := generateTestKey(t)
	otherKey := generateTestKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []JWK{testJWK(t, key, "k1")}})
	}))
	defer server.Close()

	client, _ := New(server.URL, "app-1")
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}
	now := time.Now()

	cases := []struct {
		name    string
		token   func() string
		options VerifyOptions
		want    error
	}{
		{
			name:    "wrong signature",
			token:   func() string { return signTestIDToken(t, otherKey, "k1", validClaims(now)) },
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenSignature,
		},
		{
			name: "wrong issuer",
			token: func() string {
				claims := validClaims(now)
				claims["iss"] = "https://evil.example"
				return signTestIDToken(t, key, "k1", claims)
			},
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenIssuer,
		},
		{
			name: "wrong audience",
			token: func() string {
				claims := validClaims(now)
				claims["aud"] = []string{"someone-else"}
				return signTestIDToken(t, key, "k1", claims)
			},
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenAudience,
		},
		{
			name: "wrong nonce",
			token: func() string {
				return signTestIDToken(t, key, "k1", validClaims(now))
			},
			options: VerifyOptions{ClientID: "client-1", Nonce: "another-nonce"},
			want:    ErrIDTokenNonce,
		},
		{
			name: "expired",
			token: func() string {
				claims := validClaims(now)
				claims["exp"] = now.Add(-2 * time.Minute).Unix()
				return signTestIDToken(t, key, "k1", claims)
			},
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenExpired,
		},
		{
			name: "issued in the future",
			token: func() string {
				claims := validClaims(now)
				claims["iat"] = now.Add(5 * time.Minute).Unix()
				return signTestIDToken(t, key, "k1", claims)
			},
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenNotYetValid,
		},
		{
			name: "missing exp",
			token: func() string {
				claims := validClaims(now)
				delete(claims, "exp")
				return signTestIDToken(t, key, "k1", claims)
			},
			options: VerifyOptions{ClientID: "client-1"},
			want:    ErrIDTokenMalformed,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := client.VerifyIDToken(context.Background(), config, testCase.token(), testCase.options)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("got %v, want %v", err, testCase.want)
			}
		})
	}

	if _, err := client.VerifyIDToken(context.Background(), config, "not-a-jwt", VerifyOptions{ClientID: "client-1"}); !errors.Is(err, ErrIDTokenMalformed) {
		t.Fatalf("malformed token: %v", err)
	}
	if _, err := client.VerifyIDToken(context.Background(), config, signTestIDToken(t, key, "k1", validClaims(now)), VerifyOptions{}); !errors.Is(err, ErrIDTokenMalformed) {
		t.Fatalf("missing client id must be rejected: %v", err)
	}
}

func TestVerifyIDTokenLeeway(t *testing.T) {
	key := generateTestKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []JWK{testJWK(t, key, "k1")}})
	}))
	defer server.Close()

	client, _ := New(server.URL, "app-1")
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}
	now := time.Now()
	claims := validClaims(now)
	claims["exp"] = now.Add(-10 * time.Second).Unix()
	token := signTestIDToken(t, key, "k1", claims)

	if _, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{ClientID: "client-1"}); err != nil {
		t.Fatalf("default 30s leeway should accept a 10s-old expiry: %v", err)
	}
	if _, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{ClientID: "client-1", Leeway: time.Second}); !errors.Is(err, ErrIDTokenExpired) {
		t.Fatalf("small leeway must reject a 10s-old expiry, got %v", err)
	}
}

func TestVerifyIDTokenUnknownKidRefetchesOnce(t *testing.T) {
	firstKey := generateTestKey(t)
	rotatedKey := generateTestKey(t)
	var jwksCalls int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls := atomic.AddInt32(&jwksCalls, 1)
		keys := []JWK{testJWK(t, firstKey, "k1")}
		if calls >= 2 {
			keys = append(keys, testJWK(t, rotatedKey, "k2"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	defer server.Close()

	client, _ := New(server.URL, "app-1")
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}
	now := time.Now()

	// The rotated key is not in the cached set: one forced fetch must find it.
	token := signTestIDToken(t, rotatedKey, "k2", validClaims(now))
	if _, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{ClientID: "client-1"}); err != nil {
		t.Fatalf("rotated key should verify after one refetch: %v", err)
	}
	if calls := atomic.LoadInt32(&jwksCalls); calls != 2 {
		t.Fatalf("expected 2 JWKS fetches (initial + one refetch), got %d", calls)
	}

	// Same key again is cached: no further fetch.
	if _, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{ClientID: "client-1"}); err != nil {
		t.Fatalf("cached key should verify: %v", err)
	}
	if calls := atomic.LoadInt32(&jwksCalls); calls != 2 {
		t.Fatalf("cached verification must not fetch again, got %d", calls)
	}

	// A kid that is really absent still fails after exactly one refetch.
	missing := signTestIDToken(t, generateTestKey(t), "unknown-kid", validClaims(now))
	if _, err := client.VerifyIDToken(context.Background(), config, missing, VerifyOptions{ClientID: "client-1"}); !errors.Is(err, ErrIDTokenKeyNotFound) {
		t.Fatalf("unknown kid: got %v, want ErrIDTokenKeyNotFound", err)
	}
	if calls := atomic.LoadInt32(&jwksCalls); calls != 3 {
		t.Fatalf("unknown kid must trigger exactly one refetch (total 3), got %d", calls)
	}
}

func TestVerifyIDTokenRejectsUnsupportedAlgorithms(t *testing.T) {
	key := generateTestKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []JWK{testJWK(t, key, "k1")}})
	}))
	defer server.Close()

	client, _ := New(server.URL, "app-1")
	config := &OIDCConfiguration{Issuer: testIssuer, JWKSURI: server.URL + "/jwks"}

	for _, alg := range []string{"none", "HS256", "RS512"} {
		header, _ := json.Marshal(map[string]string{"alg": alg, "kid": "k1"})
		payload, _ := json.Marshal(validClaims(time.Now()))
		token := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
		if _, err := client.VerifyIDToken(context.Background(), config, token, VerifyOptions{ClientID: "client-1"}); !errors.Is(err, ErrIDTokenMalformed) {
			t.Fatalf("alg %q must be rejected, got %v", alg, err)
		}
	}
}
