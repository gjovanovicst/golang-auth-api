package webhook

import (
	"errors"
	"testing"
)

func mustCipher(t *testing.T, currentKey string, currentVersion int16, previousKey string, previousVersion int16) *Cipher {
	t.Helper()
	cipher, err := NewRotatingCipher(currentKey, currentVersion, previousKey, previousVersion)
	if err != nil {
		t.Fatalf("NewRotatingCipher: %v", err)
	}
	return cipher
}

func TestRotatingCipherReadsOldAndWritesNew(t *testing.T) {
	oldKey := newTestKey(t)
	newKey := newTestKey(t)
	const oldVersion, newVersion int16 = 1, 2

	oldCipher := mustCipher(t, oldKey, oldVersion, "", 0)
	legacy, version, err := oldCipher.Encrypt("whsec_legacy")
	if err != nil {
		t.Fatalf("encrypt with old key: %v", err)
	}
	if version != oldVersion {
		t.Fatalf("old cipher version: got %d", version)
	}

	rotated := mustCipher(t, newKey, newVersion, oldKey, oldVersion)

	decrypted, err := rotated.Decrypt(legacy, oldVersion)
	if err != nil {
		t.Fatalf("decrypt legacy ciphertext: %v", err)
	}
	if decrypted != "whsec_legacy" {
		t.Fatalf("decrypted value: %q", decrypted)
	}

	fresh, freshVersion, err := rotated.Encrypt("whsec_fresh")
	if err != nil {
		t.Fatalf("encrypt with new key: %v", err)
	}
	if freshVersion != newVersion {
		t.Fatalf("new ciphertext version: got %d, want %d", freshVersion, newVersion)
	}

	if _, err := oldCipher.Decrypt(fresh, freshVersion); !errors.Is(err, ErrUnknownKeyVersion) {
		t.Fatalf("old cipher must not know the new version, got %v", err)
	}

	if got := rotated.Versions(); len(got) != 2 || got[0] != oldVersion || got[1] != newVersion {
		t.Fatalf("versions: %v", got)
	}
	if rotated.CurrentVersion() != newVersion {
		t.Fatalf("current version: %d", rotated.CurrentVersion())
	}
}

func TestRotatingCipherValidation(t *testing.T) {
	key := newTestKey(t)
	other := newTestKey(t)

	cases := map[string]struct {
		currentKey      string
		currentVersion  int16
		previousKey     string
		previousVersion int16
		err             error
	}{
		"previous without current": {currentKey: "", currentVersion: 1, previousKey: key, previousVersion: 1, err: ErrEncryptionKeyInvalid},
		"zero current version":     {currentKey: key, currentVersion: 0, previousKey: "", previousVersion: 0, err: ErrEncryptionKeyInvalid},
		"previous version zero":    {currentKey: key, currentVersion: 2, previousKey: other, previousVersion: 0, err: ErrEncryptionKeyInvalid},
		"same versions":            {currentKey: key, currentVersion: 2, previousKey: other, previousVersion: 2, err: ErrEncryptionKeyInvalid},
		"invalid previous key":     {currentKey: key, currentVersion: 2, previousKey: "not-a-key", previousVersion: 1, err: ErrEncryptionKeyInvalid},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewRotatingCipher(testCase.currentKey, testCase.currentVersion, testCase.previousKey, testCase.previousVersion)
			if !errors.Is(err, testCase.err) {
				t.Fatalf("expected %v, got %v", testCase.err, err)
			}
		})
	}
}

func TestRotatingCipherWithoutKeysIsDisabled(t *testing.T) {
	cipher, err := NewRotatingCipher("", 0, "", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cipher != nil {
		t.Fatal("expected a nil cipher when no keys are configured")
	}
	if cipher.Enabled() || cipher.CanDecryptVersion(1) || cipher.Versions() != nil {
		t.Fatal("nil cipher must report disabled")
	}
}

func TestReencryptEndpointSecretsRequiresCipher(t *testing.T) {
	_, err := ReencryptEndpointSecrets(nil, nil, false)
	if !errors.Is(err, ErrEncryptionKeyMissing) {
		t.Fatalf("expected ErrEncryptionKeyMissing, got %v", err)
	}
}
