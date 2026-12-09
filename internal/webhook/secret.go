package webhook

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// CurrentSecretKeyVersion is the key version written for secrets encrypted by this
// build. It is stored next to the ciphertext so a future key rotation can decrypt
// old rows while writing new ones.
const CurrentSecretKeyVersion int16 = 1

var (
	// ErrEncryptionKeyMissing is returned when a webhook secret has to be encrypted or
	// decrypted but WEBHOOK_SECRET_ENCRYPTION_KEY is not configured.
	ErrEncryptionKeyMissing = errors.New("webhook secret encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")

	// ErrEncryptionKeyInvalid is returned when the configured key is not base64 for
	// exactly 32 bytes.
	ErrEncryptionKeyInvalid = errors.New("WEBHOOK_SECRET_ENCRYPTION_KEY must be a base64-encoded 32-byte key")

	// ErrUnknownKeyVersion is returned when stored ciphertext names a key version this
	// build cannot decrypt.
	ErrUnknownKeyVersion = errors.New("unsupported webhook secret key version")

	// ErrSecretDecrypt is returned when the ciphertext fails authentication, which means
	// a wrong key, a corrupted row or a tampered value.
	ErrSecretDecrypt = errors.New("failed to decrypt webhook secret")
)

// Cipher encrypts webhook signing secrets at rest with AES-256-GCM.
// A nil *Cipher is a valid value that reports ErrEncryptionKeyMissing instead of
// panicking, so callers can decide whether encryption is mandatory.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher builds a Cipher from a base64-encoded 32-byte key.
// An empty key returns (nil, nil): encryption stays off and Service.EnsureKeyMaterial
// decides whether that is safe for the current data.
func NewCipher(encodedKey string) (*Cipher, error) {
	key := strings.TrimSpace(encodedKey)
	if key == "" {
		return nil, nil
	}

	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(key)
		if err != nil {
			return nil, ErrEncryptionKeyInvalid
		}
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("%w: got %d bytes", ErrEncryptionKeyInvalid, len(raw))
	}

	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize webhook secret cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize webhook secret AEAD: %w", err)
	}

	return &Cipher{aead: aead}, nil
}

// Enabled reports whether a key is configured.
func (c *Cipher) Enabled() bool {
	return c != nil
}

// Encrypt seals plaintext and returns nonce||ciphertext plus the key version to store.
func (c *Cipher) Encrypt(plaintext string) ([]byte, int16, error) {
	if c == nil {
		return nil, 0, ErrEncryptionKeyMissing
	}

	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, 0, fmt.Errorf("failed to generate webhook secret nonce: %w", err)
	}

	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return sealed, CurrentSecretKeyVersion, nil
}

// Decrypt opens nonce||ciphertext produced by Encrypt with the given key version.
func (c *Cipher) Decrypt(ciphertext []byte, version int16) (string, error) {
	if c == nil {
		return "", ErrEncryptionKeyMissing
	}
	if version != CurrentSecretKeyVersion {
		return "", fmt.Errorf("%w: %d", ErrUnknownKeyVersion, version)
	}

	nonceSize := c.aead.NonceSize()
	if len(ciphertext) <= nonceSize {
		return "", ErrSecretDecrypt
	}

	plaintext, err := c.aead.Open(nil, ciphertext[:nonceSize], ciphertext[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrSecretDecrypt, err)
	}

	return string(plaintext), nil
}
