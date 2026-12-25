package scim

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

const tokenPrefix = "scim_" // #nosec G101 -- display/namespace prefix, not a credential

// GenerateToken returns a new random SCIM bearer token, its SHA-256 hash for storage and a
// short display prefix. The plaintext is only returned to the caller creating/rotating it.
func GenerateToken() (plaintext, hash, prefix string, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", "", "", err
	}
	plaintext = tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	prefixLen := len(tokenPrefix) + 8
	if len(plaintext) < prefixLen {
		prefixLen = len(plaintext)
	}
	return plaintext, HashToken(plaintext), plaintext[:prefixLen], nil
}

// HashToken returns the hex SHA-256 digest stored for a SCIM bearer token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
