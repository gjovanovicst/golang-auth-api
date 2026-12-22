package authapi

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// defaultIDTokenLeeway absorbs small clock differences between the provider and the
	// relying party when checking exp/iat.
	defaultIDTokenLeeway = 30 * time.Second
	// maxIDTokenSize caps the token we are willing to parse, so a hostile header cannot
	// make the verifier allocate without bound.
	maxIDTokenSize = 16 * 1024
)

// ID token verification failures. They are sentinel values so callers can write
// errors.Is(err, authapi.ErrIDTokenSignature) instead of matching message strings.
var (
	ErrIDTokenMalformed   = errors.New("authapi: malformed ID token")
	ErrIDTokenSignature   = errors.New("authapi: ID token signature is invalid")
	ErrIDTokenIssuer      = errors.New("authapi: ID token issuer mismatch")
	ErrIDTokenAudience    = errors.New("authapi: ID token audience mismatch")
	ErrIDTokenNonce       = errors.New("authapi: ID token nonce mismatch")
	ErrIDTokenExpired     = errors.New("authapi: ID token has expired")
	ErrIDTokenNotYetValid = errors.New("authapi: ID token is not valid yet")
	ErrIDTokenKeyNotFound = errors.New("authapi: no signing key for the ID token kid")
)

// VerifyOptions controls the claim checks performed by VerifyIDToken.
type VerifyOptions struct {
	// ClientID is the expected audience (required).
	ClientID string
	// Nonce, when non-empty, must equal the token's nonce claim.
	Nonce string
	// Leeway absorbs clock skew on exp/iat. Zero means 30 seconds.
	Leeway time.Duration
}

// AudienceClaim is the JWT "aud" claim, which may be a string or an array of strings.
type AudienceClaim []string

// UnmarshalJSON accepts both encodings.
func (a *AudienceClaim) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*a = AudienceClaim{single}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return fmt.Errorf("authapi: aud must be a string or an array of strings: %w", err)
	}
	*a = AudienceClaim(many)
	return nil
}

// Contains reports whether the audience list includes value.
func (a AudienceClaim) Contains(value string) bool {
	for _, item := range a {
		if item == value {
			return true
		}
	}
	return false
}

// IDTokenClaims are the typed claims VerifyIDToken returns after the signature and the
// standard checks passed. The JWT header and any untyped claims are dropped.
type IDTokenClaims struct {
	Subject       string        `json:"sub"`
	Issuer        string        `json:"iss"`
	Audience      AudienceClaim `json:"aud"`
	ExpiresAt     int64         `json:"exp"`
	IssuedAt      int64         `json:"iat"`
	NotBefore     int64         `json:"nbf,omitempty"`
	Nonce         string        `json:"nonce"`
	Email         string        `json:"email"`
	EmailVerified bool          `json:"email_verified"`
	Name          string        `json:"name"`
	AuthTime      int64         `json:"auth_time,omitempty"`
}

type idTokenHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// VerifyIDToken verifies an RS256 ID token against the provider's JWKS and returns its
// typed claims.
//
// Checks, in order: structure and RS256 only; signature against the key named by the
// token's kid (refetching the JWKS once when the kid is unknown, which is what a key
// rotation looks like to a relying party); issuer from the discovery document; audience
// must contain options.ClientID; nonce when expected; exp and iat with options.Leeway.
// Each failure wraps one of the ErrIDToken* sentinels.
//
// The checks follow the relying-party rules in OpenID Connect Core 1.0 §3.1.3.7.
func (c *Client) VerifyIDToken(ctx context.Context, config *OIDCConfiguration, rawToken string, options VerifyOptions) (*IDTokenClaims, error) {
	if config == nil {
		return nil, fmt.Errorf("%w: discovery configuration is required", ErrIDTokenMalformed)
	}
	if strings.TrimSpace(options.ClientID) == "" {
		return nil, fmt.Errorf("%w: VerifyOptions.ClientID is required", ErrIDTokenMalformed)
	}
	if len(rawToken) == 0 || len(rawToken) > maxIDTokenSize {
		return nil, fmt.Errorf("%w: token length is out of range", ErrIDTokenMalformed)
	}

	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, fmt.Errorf("%w: expected three dot-separated parts", ErrIDTokenMalformed)
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: header is not base64url: %v", ErrIDTokenMalformed, err)
	}
	var header idTokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: header is not JSON: %v", ErrIDTokenMalformed, err)
	}
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("%w: unsupported algorithm %q (only RS256 is accepted)", ErrIDTokenMalformed, header.Alg)
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: signature is not base64url: %v", ErrIDTokenMalformed, err)
	}

	key, err := c.verificationKey(ctx, config, header.Kid)
	if err != nil {
		return nil, err
	}

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIDTokenSignature, err)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: payload is not base64url: %v", ErrIDTokenMalformed, err)
	}
	var claims IDTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, fmt.Errorf("%w: payload is not JSON: %v", ErrIDTokenMalformed, err)
	}

	if config.Issuer == "" {
		return nil, fmt.Errorf("%w: discovery configuration has no issuer", ErrIDTokenIssuer)
	}
	if claims.Issuer != config.Issuer {
		return nil, fmt.Errorf("%w: token issuer %q, expected %q", ErrIDTokenIssuer, claims.Issuer, config.Issuer)
	}
	if !claims.Audience.Contains(options.ClientID) {
		return nil, fmt.Errorf("%w: token audience %v does not include %q", ErrIDTokenAudience, []string(claims.Audience), options.ClientID)
	}
	if options.Nonce != "" && claims.Nonce != options.Nonce {
		return nil, fmt.Errorf("%w: token nonce does not match", ErrIDTokenNonce)
	}

	leeway := options.Leeway
	if leeway <= 0 {
		leeway = defaultIDTokenLeeway
	}
	now := time.Now()
	if claims.ExpiresAt <= 0 {
		return nil, fmt.Errorf("%w: token has no exp claim", ErrIDTokenMalformed)
	}
	if now.After(time.Unix(claims.ExpiresAt, 0).Add(leeway)) {
		return nil, fmt.Errorf("%w: expired at %s", ErrIDTokenExpired, time.Unix(claims.ExpiresAt, 0).UTC().Format(time.RFC3339))
	}
	if claims.IssuedAt > 0 && now.Add(leeway).Before(time.Unix(claims.IssuedAt, 0)) {
		return nil, fmt.Errorf("%w: iat is in the future", ErrIDTokenNotYetValid)
	}
	if claims.NotBefore > 0 && now.Add(leeway).Before(time.Unix(claims.NotBefore, 0)) {
		return nil, fmt.Errorf("%w: nbf is in the future", ErrIDTokenNotYetValid)
	}

	return &claims, nil
}

// verificationKey finds the RSA key for kid. A kid missing from the cached set triggers
// exactly one forced JWKS fetch: after a rotation the provider publishes the new key,
// the cache still has the old set, and the token names the new kid.
func (c *Client) verificationKey(ctx context.Context, config *OIDCConfiguration, kid string) (*rsa.PublicKey, error) {
	keys, err := c.JWKS(ctx, config)
	if err != nil {
		return nil, err
	}
	if key, ok := rsaKeyForKid(keys, kid); ok {
		return key, nil
	}

	keys, err = c.fetchJWKS(ctx, config, true)
	if err != nil {
		return nil, err
	}
	if key, ok := rsaKeyForKid(keys, kid); ok {
		return key, nil
	}

	return nil, fmt.Errorf("%w: %q is not in the refreshed key set", ErrIDTokenKeyNotFound, kid)
}

func rsaKeyForKid(keys []JWK, kid string) (*rsa.PublicKey, bool) {
	for _, jwk := range keys {
		if jwk.Kty != "RSA" {
			continue
		}
		if kid == "" || jwk.Kid == kid {
			key, err := jwk.RSAPublicKey()
			if err != nil {
				continue
			}
			return key, true
		}
	}
	return nil, false
}
