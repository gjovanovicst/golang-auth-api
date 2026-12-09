package webhook

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func newTestKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("failed to generate test key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

func TestNewCipherWithoutKeyIsDisabled(t *testing.T) {
	c, err := NewCipher("   ")
	if err != nil {
		t.Fatalf("empty key should not error, got %v", err)
	}
	if c != nil {
		t.Fatal("expected a nil cipher when no key is configured")
	}
	if c.Enabled() {
		t.Fatal("nil cipher must report Enabled() == false")
	}
}

func TestNewCipherRejectsInvalidKeys(t *testing.T) {
	cases := map[string]string{
		"not base64":     "this is not base64!",
		"16 bytes":       base64.StdEncoding.EncodeToString(make([]byte, 16)),
		"33 bytes":       base64.StdEncoding.EncodeToString(make([]byte, 33)),
		"padded garbage": "AAAA",
	}

	for name, key := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewCipher(key); !errors.Is(err, ErrEncryptionKeyInvalid) {
				t.Fatalf("expected ErrEncryptionKeyInvalid, got %v", err)
			}
		})
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}

	plaintext := "whsec_0123456789abcdef"
	ciphertext, version, err := c.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if version != CurrentSecretKeyVersion {
		t.Fatalf("expected key version %d, got %d", CurrentSecretKeyVersion, version)
	}
	if bytes.Contains(ciphertext, []byte(plaintext)) {
		t.Fatal("ciphertext must not contain the plaintext")
	}

	recovered, err := c.Decrypt(ciphertext, version)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if recovered != plaintext {
		t.Fatalf("round trip mismatch: got %q", recovered)
	}

	second, _, err := c.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("second Encrypt failed: %v", err)
	}
	if bytes.Equal(ciphertext, second) {
		t.Fatal("two encryptions of the same value must differ (random nonce)")
	}
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	c, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}

	ciphertext, version, err := c.Encrypt("whsec_tamper_me")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	ciphertext[len(ciphertext)-1] ^= 0xff

	if _, err := c.Decrypt(ciphertext, version); !errors.Is(err, ErrSecretDecrypt) {
		t.Fatalf("expected ErrSecretDecrypt, got %v", err)
	}
}

func TestDecryptRejectsTruncatedCiphertext(t *testing.T) {
	c, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}

	if _, err := c.Decrypt([]byte("short"), CurrentSecretKeyVersion); !errors.Is(err, ErrSecretDecrypt) {
		t.Fatalf("expected ErrSecretDecrypt, got %v", err)
	}
}

func TestDecryptRejectsWrongKey(t *testing.T) {
	first, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}
	second, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}

	ciphertext, version, err := first.Encrypt("whsec_cross_key")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if _, err := second.Decrypt(ciphertext, version); !errors.Is(err, ErrSecretDecrypt) {
		t.Fatalf("expected ErrSecretDecrypt with a different key, got %v", err)
	}
}

func TestDecryptRejectsUnknownKeyVersion(t *testing.T) {
	c, err := NewCipher(newTestKey(t))
	if err != nil {
		t.Fatalf("failed to build cipher: %v", err)
	}

	ciphertext, _, err := c.Encrypt("whsec_versioned")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if _, err := c.Decrypt(ciphertext, 99); !errors.Is(err, ErrUnknownKeyVersion) {
		t.Fatalf("expected ErrUnknownKeyVersion, got %v", err)
	}
}

func TestNilCipherReturnsKeyMissing(t *testing.T) {
	var c *Cipher

	if _, _, err := c.Encrypt("whsec_nil"); !errors.Is(err, ErrEncryptionKeyMissing) {
		t.Fatalf("expected ErrEncryptionKeyMissing, got %v", err)
	}
	if _, err := c.Decrypt([]byte("x"), CurrentSecretKeyVersion); !errors.Is(err, ErrEncryptionKeyMissing) {
		t.Fatalf("expected ErrEncryptionKeyMissing, got %v", err)
	}
}

func TestGenerateSecret(t *testing.T) {
	first, err := generateSecret()
	if err != nil {
		t.Fatalf("generateSecret failed: %v", err)
	}
	second, err := generateSecret()
	if err != nil {
		t.Fatalf("generateSecret failed: %v", err)
	}

	if !strings.HasPrefix(first, secretPrefix) {
		t.Fatalf("secret %q is missing the %q prefix", first, secretPrefix)
	}
	if len(first) != len(secretPrefix)+64 {
		t.Fatalf("expected 32 random bytes as hex, got %d characters", len(first))
	}
	if first == second {
		t.Fatal("two generated secrets must differ")
	}
}
