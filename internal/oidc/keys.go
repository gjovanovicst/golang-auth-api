package oidc

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
)

const rsaKeyBits = 2048

// GenerateRSAKey generates a new 2048-bit RSA private key.
func GenerateRSAKey() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, rsaKeyBits)
}

// PrivateKeyToPEM serialises an RSA private key to a PKCS#8 PEM block.
func PrivateKeyToPEM(key *rsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("marshal rsa private key: %w", err)
	}
	block := &pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	}
	return string(pem.EncodeToMemory(block)), nil
}

// PEMToPrivateKey parses a PKCS#8 PEM-encoded RSA private key.
func PEMToPrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse pkcs8 private key: %w", err)
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("PEM does not contain an RSA private key")
	}
	return rsaKey, nil
}

// JWKS represents a JSON Web Key Set.
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// JWK is a single JSON Web Key (RSA public key, RS256).
type JWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// PublicKeyToJWK converts an RSA public key to a JWK.
// kid is the key identifier (typically the app UUID).
func PublicKeyToJWK(pub *rsa.PublicKey, kid string) JWK {
	// N and E are big-endian unsigned integers, base64url-encoded without padding.
	nBytes := pub.N.Bytes()
	eInt := big.NewInt(int64(pub.E))
	eBytes := eInt.Bytes()

	return JWK{
		Kty: "RSA",
		Use: "sig",
		Alg: "RS256",
		Kid: kid,
		N:   base64.RawURLEncoding.EncodeToString(nBytes),
		E:   base64.RawURLEncoding.EncodeToString(eBytes),
	}
}

// PublicKeyToPEM serialises an RSA public key to a PKIX PEM block. The previous signing
// key is stored in this form so the JWKS can keep publishing it after a rotation.
func PublicKeyToPEM(pub *rsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", fmt.Errorf("marshal rsa public key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

// PEMToPublicKey parses a PKIX PEM-encoded RSA public key.
func PEMToPublicKey(pemStr string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse pkix public key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("PEM does not contain an RSA public key")
	}
	return rsaKey, nil
}

// KeyID returns a stable kid derived from the public key (base64url of the first 16
// bytes of its SHA-256 over the PKIX encoding). It falls back to the supplied identifier
// when the key cannot be encoded.
func KeyID(pub *rsa.PublicKey, fallback string) string {
	if pub == nil {
		return fallback
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return fallback
	}
	sum := sha256.Sum256(der)
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// CurrentKeyID is the kid of the key that signs new ID tokens. Before the first rotation
// it is the application UUID, which is what existing tokens carry.
func CurrentKeyID(app *models.Application) string {
	if app == nil {
		return ""
	}
	if app.OIDCCurrentKeyID != "" {
		return app.OIDCCurrentKeyID
	}
	return app.ID.String()
}

// JWKSFor builds the key set for an application at a point in time: the current public
// key, plus the previous public key while its retirement deadline is in the future. The
// previous key keeps the kid it was published under, so tokens signed before a rotation
// still verify until they expire.
func JWKSFor(app *models.Application, currentKey *rsa.PrivateKey, now time.Time) []JWK {
	if app == nil || currentKey == nil {
		return nil
	}

	keys := []JWK{PublicKeyToJWK(&currentKey.PublicKey, CurrentKeyID(app))}

	if app.OIDCPreviousPublicKey == "" || app.OIDCPreviousKeyRetireAt == nil || !now.Before(*app.OIDCPreviousKeyRetireAt) {
		return keys
	}
	previous, err := PEMToPublicKey(app.OIDCPreviousPublicKey)
	if err != nil {
		return keys
	}
	previousKID := app.OIDCPreviousKeyID
	if previousKID == "" {
		previousKID = app.ID.String()
	}
	keys = append(keys, PublicKeyToJWK(previous, previousKID))

	return keys
}
