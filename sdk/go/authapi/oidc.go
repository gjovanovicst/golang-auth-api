package authapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// jwksTTL is how long a fetched key set is reused.
const jwksTTL = 5 * time.Minute

// OIDCConfiguration is the subset of the discovery document the helpers use.
type OIDCConfiguration struct {
	Issuer                        string   `json:"issuer"`
	AuthorizationEndpoint         string   `json:"authorization_endpoint"`
	TokenEndpoint                 string   `json:"token_endpoint"`
	UserInfoEndpoint              string   `json:"userinfo_endpoint"`
	JWKSURI                       string   `json:"jwks_uri"`
	EndSessionEndpoint            string   `json:"end_session_endpoint"`
	ScopesSupported               []string `json:"scopes_supported"`
	ResponseTypesSupported        []string `json:"response_types_supported"`
	CodeChallengeMethodsSupported []string `json:"code_challenge_methods_supported"`
}

// OIDCTokens is the token endpoint response.
type OIDCTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

// OIDCDiscovery fetches the provider metadata for the client's application. The request
// goes to /oidc/{app_id}/.well-known/openid-configuration and carries no X-App-ID.
func (c *Client) OIDCDiscovery(ctx context.Context) (*OIDCConfiguration, error) {
	var config OIDCConfiguration
	_, err := c.send(ctx, request{
		method:     http.MethodGet,
		path:       "/oidc/" + url.PathEscape(c.appID) + "/.well-known/openid-configuration",
		skipAppID:  true,
		idempotent: true,
	}, &config)
	if err != nil {
		return nil, err
	}
	return &config, nil
}

// PKCEChallenge is a verifier and its S256 challenge.
type PKCEChallenge struct {
	Verifier  string
	Challenge string
}

// GeneratePKCE returns a fresh code verifier and S256 challenge (RFC 7636).
func GeneratePKCE() (*PKCEChallenge, error) {
	verifier, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(verifier))
	return &PKCEChallenge{
		Verifier:  verifier,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]),
	}, nil
}

// RandomState returns a random value for the OAuth state parameter.
func RandomState() (string, error) {
	return randomToken(32)
}

// AuthorizationRequest describes what the browser should be sent to.
type AuthorizationRequest struct {
	ClientID      string
	RedirectURI   string
	Scopes        []string // defaults to openid profile email
	State         string
	Nonce         string
	CodeChallenge string // PKCE S256 challenge, optional but recommended
	Prompt        string // login, consent, none
	LoginHint     string
}

// AuthorizationURL builds the URL to redirect the browser to.
func (c *Client) AuthorizationURL(config *OIDCConfiguration, request AuthorizationRequest) (string, error) {
	if config == nil || config.AuthorizationEndpoint == "" {
		return "", errors.New("authapi: discovery document has no authorization endpoint")
	}

	endpoint, err := url.Parse(config.AuthorizationEndpoint)
	if err != nil {
		return "", fmt.Errorf("authapi: invalid authorization endpoint: %w", err)
	}

	scopes := request.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}

	query := endpoint.Query()
	query.Set("response_type", "code")
	query.Set("client_id", request.ClientID)
	query.Set("redirect_uri", request.RedirectURI)
	query.Set("scope", strings.Join(scopes, " "))
	if request.State != "" {
		query.Set("state", request.State)
	}
	if request.Nonce != "" {
		query.Set("nonce", request.Nonce)
	}
	if request.CodeChallenge != "" {
		query.Set("code_challenge", request.CodeChallenge)
		query.Set("code_challenge_method", "S256")
	}
	if request.Prompt != "" {
		query.Set("prompt", request.Prompt)
	}
	if request.LoginHint != "" {
		query.Set("login_hint", request.LoginHint)
	}
	endpoint.RawQuery = query.Encode()

	return endpoint.String(), nil
}

// ExchangeCode trades an authorization code for tokens. clientSecret may be empty for a
// public client that relies on PKCE.
func (c *Client) ExchangeCode(ctx context.Context, config *OIDCConfiguration, code, redirectURI, codeVerifier, clientID, clientSecret string) (*OIDCTokens, error) {
	if config == nil || config.TokenEndpoint == "" {
		return nil, errors.New("authapi: discovery document has no token endpoint")
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}

	var tokens OIDCTokens
	_, err := c.send(ctx, request{
		method:      http.MethodPost,
		absoluteURL: config.TokenEndpoint,
		form:        form,
		skipAppID:   true,
	}, &tokens)
	if err != nil {
		return nil, err
	}
	return &tokens, nil
}

// UserInfo calls the provider's userinfo endpoint with the given access token.
func (c *Client) UserInfo(ctx context.Context, config *OIDCConfiguration, accessToken string) (map[string]any, error) {
	if config == nil || config.UserInfoEndpoint == "" {
		return nil, errors.New("authapi: discovery document has no userinfo endpoint")
	}

	var claims map[string]any
	_, err := c.send(ctx, request{
		method:      http.MethodGet,
		absoluteURL: config.UserInfoEndpoint,
		bearer:      accessToken,
		skipAppID:   true,
		idempotent:  true,
	}, &claims)
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// JWK is one key from the provider's key set.
type JWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// RSAPublicKey converts an RSA JWK into a *rsa.PublicKey.
func (j JWK) RSAPublicKey() (*rsa.PublicKey, error) {
	if j.Kty != "RSA" {
		return nil, fmt.Errorf("authapi: unsupported key type %q", j.Kty)
	}

	modulus, err := base64.RawURLEncoding.DecodeString(j.N)
	if err != nil {
		return nil, fmt.Errorf("authapi: decode modulus: %w", err)
	}
	exponent, err := base64.RawURLEncoding.DecodeString(j.E)
	if err != nil {
		return nil, fmt.Errorf("authapi: decode exponent: %w", err)
	}

	e := 0
	for _, b := range exponent {
		e = e<<8 + int(b)
	}
	if e == 0 {
		return nil, errors.New("authapi: empty RSA exponent")
	}

	return &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: e}, nil
}

type jwksCacheEntry struct {
	keys      []JWK
	fetchedAt time.Time
}

// jsonWebKeySet is the wire shape of a JWKS document.
type jsonWebKeySet struct {
	Keys []JWK `json:"keys"`
}

// JWKS returns the provider's keys, cached for five minutes per key-set URI.
func (c *Client) JWKS(ctx context.Context, config *OIDCConfiguration) ([]JWK, error) {
	return c.fetchJWKS(ctx, config, false)
}

// fetchJWKS returns the key set. With force it bypasses the cache, which is how
// VerifyIDToken handles a kid that is not in the cached set after a key rotation.
func (c *Client) fetchJWKS(ctx context.Context, config *OIDCConfiguration, force bool) ([]JWK, error) {
	if config == nil || config.JWKSURI == "" {
		return nil, errors.New("authapi: discovery document has no jwks_uri")
	}

	if !force {
		c.oidcMu.Lock()
		if entry, ok := c.jwksByID[config.JWKSURI]; ok && time.Since(entry.fetchedAt) < jwksTTL {
			keys := entry.keys
			c.oidcMu.Unlock()
			return keys, nil
		}
		c.oidcMu.Unlock()
	}

	var document jsonWebKeySet
	_, err := c.send(ctx, request{
		method:      http.MethodGet,
		absoluteURL: config.JWKSURI,
		skipAppID:   true,
		idempotent:  true,
	}, &document)
	if err != nil {
		return nil, err
	}

	c.oidcMu.Lock()
	if c.jwksByID == nil {
		c.jwksByID = map[string]jwksCacheEntry{}
	}
	c.jwksByID[config.JWKSURI] = jwksCacheEntry{keys: document.Keys, fetchedAt: time.Now()}
	c.oidcMu.Unlock()

	return document.Keys, nil
}

// SigningKey finds the key with the given kid (or the first RSA key when kid is empty).
func (c *Client) SigningKey(ctx context.Context, config *OIDCConfiguration, kid string) (*rsa.PublicKey, error) {
	keys, err := c.JWKS(ctx, config)
	if err != nil {
		return nil, err
	}

	for _, key := range keys {
		if key.Kty != "RSA" {
			continue
		}
		if kid == "" || key.Kid == kid {
			return key.RSAPublicKey()
		}
	}

	return nil, fmt.Errorf("authapi: no RSA signing key for kid %q", kid)
}

// randomToken returns n random bytes as a base64url string.
func randomToken(n int) (string, error) {
	buffer := make([]byte, n)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("authapi: generate random value: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
