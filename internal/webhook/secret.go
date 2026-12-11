package webhook

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// CurrentSecretKeyVersion is the version written when only one key is configured. An
// installation that rotates keys sets WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION explicitly.
const CurrentSecretKeyVersion int16 = 1

var (
	// ErrEncryptionKeyMissing is returned when a webhook secret has to be encrypted or
	// decrypted but WEBHOOK_SECRET_ENCRYPTION_KEY is not configured.
	ErrEncryptionKeyMissing = errors.New("webhook secret encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")

	// ErrEncryptionKeyInvalid is returned when a configured key is not base64 for
	// exactly 32 bytes.
	ErrEncryptionKeyInvalid = errors.New("webhook secret encryption key must be a base64-encoded 32-byte key")

	// ErrUnknownKeyVersion is returned when stored ciphertext names a key version this
	// build cannot decrypt.
	ErrUnknownKeyVersion = errors.New("unsupported webhook secret key version")

	// ErrSecretDecrypt is returned when the ciphertext fails authentication, which means
	// a wrong key, a corrupted row or a tampered value.
	ErrSecretDecrypt = errors.New("failed to decrypt webhook secret")
)

// Cipher encrypts webhook signing secrets at rest with AES-256-GCM.
//
// During a key rotation it holds two keys: the current one, used for every new write, and
// the previous one, used only to read rows that still carry the older version. A nil
// *Cipher is a valid value that reports ErrEncryptionKeyMissing instead of panicking, so
// callers can decide whether encryption is mandatory.
type Cipher struct {
	keys    map[int16]cipher.AEAD
	current int16
}

// NewCipher builds a single-key cipher at CurrentSecretKeyVersion.
// An empty key returns (nil, nil): encryption stays off and Service.EnsureKeyMaterial
// decides whether that is safe for the current data.
func NewCipher(encodedKey string) (*Cipher, error) {
	return NewRotatingCipher(encodedKey, CurrentSecretKeyVersion, "", 0)
}

// NewRotatingCipher builds a cipher that encrypts with the current key and can still
// decrypt rows written by the previous key.
//
// currentVersion must be >= 1. When previousKey is set, previousVersion must be >= 1 and
// different from currentVersion; the two are the identities stored on each row.
func NewRotatingCipher(currentKey string, currentVersion int16, previousKey string, previousVersion int16) (*Cipher, error) {
	currentKey = strings.TrimSpace(currentKey)
	previousKey = strings.TrimSpace(previousKey)

	if currentKey == "" && previousKey == "" {
		return nil, nil
	}
	if currentKey == "" {
		return nil, fmt.Errorf("%w: the previous key is set but the current key is empty", ErrEncryptionKeyInvalid)
	}
	if currentVersion < 1 {
		return nil, fmt.Errorf("%w: key version must be >= 1, got %d", ErrEncryptionKeyInvalid, currentVersion)
	}

	currentAEAD, err := newAEAD(currentKey)
	if err != nil {
		return nil, err
	}

	keys := map[int16]cipher.AEAD{currentVersion: currentAEAD}

	if previousKey != "" {
		if previousVersion < 1 {
			return nil, fmt.Errorf("%w: WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION must be set when a previous key is configured", ErrEncryptionKeyInvalid)
		}
		if previousVersion == currentVersion {
			return nil, fmt.Errorf("%w: current and previous key versions must differ (both %d)", ErrEncryptionKeyInvalid, currentVersion)
		}
		previousAEAD, previousErr := newAEAD(previousKey)
		if previousErr != nil {
			return nil, fmt.Errorf("previous key: %w", previousErr)
		}
		keys[previousVersion] = previousAEAD
	}

	return &Cipher{keys: keys, current: currentVersion}, nil
}

// newAEAD decodes a base64 32-byte key and returns its AES-256-GCM AEAD.
func newAEAD(encodedKey string) (cipher.AEAD, error) {
	raw, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(encodedKey)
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
	return aead, nil
}

// Enabled reports whether a key is configured.
func (c *Cipher) Enabled() bool {
	return c != nil && len(c.keys) > 0
}

// CurrentVersion is the version written for new ciphertext.
func (c *Cipher) CurrentVersion() int16 {
	if c == nil {
		return 0
	}
	return c.current
}

// Versions returns every key version this cipher can decrypt, ascending.
func (c *Cipher) Versions() []int16 {
	if c == nil {
		return nil
	}
	versions := make([]int16, 0, len(c.keys))
	for version := range c.keys {
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	return versions
}

// CanDecryptVersion reports whether a stored key version is configured.
func (c *Cipher) CanDecryptVersion(version int16) bool {
	if c == nil {
		return false
	}
	_, ok := c.keys[version]
	return ok
}

// Encrypt seals plaintext with the current key and returns nonce||ciphertext plus the
// version to store on the row.
func (c *Cipher) Encrypt(plaintext string) ([]byte, int16, error) {
	if c == nil {
		return nil, 0, ErrEncryptionKeyMissing
	}
	aead, ok := c.keys[c.current]
	if !ok {
		return nil, 0, fmt.Errorf("%w: current version %d is not configured", ErrUnknownKeyVersion, c.current)
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, 0, fmt.Errorf("failed to generate webhook secret nonce: %w", err)
	}

	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return sealed, c.current, nil
}

// Decrypt opens nonce||ciphertext with the key that matches the stored version.
func (c *Cipher) Decrypt(ciphertext []byte, version int16) (string, error) {
	if c == nil {
		return "", ErrEncryptionKeyMissing
	}
	aead, ok := c.keys[version]
	if !ok {
		return "", fmt.Errorf("%w: %d", ErrUnknownKeyVersion, version)
	}

	nonceSize := aead.NonceSize()
	if len(ciphertext) <= nonceSize {
		return "", ErrSecretDecrypt
	}

	plaintext, err := aead.Open(nil, ciphertext[:nonceSize], ciphertext[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrSecretDecrypt, err)
	}

	return string(plaintext), nil
}

// ParseKeyVersion reads a configured key version. Empty input returns the fallback;
// anything else must be an integer in [0, 32767]. Zero is only meaningful as the
// fallback for "previous version not configured" — NewRotatingCipher rejects it when a
// previous key is present.
func ParseKeyVersion(raw string, fallback int16) (int16, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.ParseInt(raw, 10, 16)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%w: key version must be an integer between 0 and 32767, got %q", ErrEncryptionKeyInvalid, raw)
	}

	// #nosec G115 -- ParseInt with bitSize 16 already guarantees the range; the explicit
	// bounds check above keeps the conversion provably safe for readers.
	return int16(value), nil
}
