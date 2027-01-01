package samlidp

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func rotatingCipher(t *testing.T, current byte, version int16, previous byte, previousVersion int16) *webhook.Cipher {
	t.Helper()
	encode := func(key byte) string {
		if key == 0 {
			return ""
		}
		return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{key}, 32))
	}
	cipher, err := webhook.NewRotatingCipher(encode(current), version, encode(previous), previousVersion)
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func TestReencryptSigningKeysKeepsIdPUsableWithoutOldKey(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newTestService(t)
	service.Cipher = rotatingCipher(t, 1, 1, 0, 0)
	appID := uuid.New()
	if _, err := service.UpdateConfig(ctx, appID, true, ""); err != nil {
		t.Fatal(err)
	}
	certificate := store.configs[appID].CurrentCertificatePEM
	both, newOnly := rotatingCipher(t, 2, 2, 1, 1), rotatingCipher(t, 2, 2, 0, 0)

	if _, err := ReencryptSigningKeys(ctx, store, newOnly, false); err == nil {
		t.Fatal("a key that cannot be decrypted was skipped silently")
	}
	if result, err := ReencryptSigningKeys(ctx, store, both, true); err != nil || result.Migrated != 1 ||
		store.configs[appID].SigningKeyKeyVersion != 1 {
		t.Fatalf("dry run=(%+v,%v) version=%d, want no write", result, err, store.configs[appID].SigningKeyKeyVersion)
	}
	if result, err := ReencryptSigningKeys(ctx, store, both, false); err != nil || result.Migrated != 1 {
		t.Fatalf("apply=(%+v,%v)", result, err)
	}
	if result, err := ReencryptSigningKeys(ctx, store, both, false); err != nil || result.Migrated != 0 || result.AlreadyCurrent != 1 {
		t.Fatalf("second run=(%+v,%v)", result, err)
	}
	service.Cipher = newOnly
	if _, err := service.IdentityProvider(ctx, appID); err != nil {
		t.Fatalf("IdP without the previous key: %v", err)
	}
	if store.configs[appID].CurrentCertificatePEM != certificate {
		t.Fatal("re-encryption changed the published certificate")
	}
}

// rotatedStore rotates the signing key between the read and the write.
type rotatedStore struct{ *memoryStore }

func (s rotatedStore) ListSigningKeys(ctx context.Context) ([]models.SAMLIdPConfig, error) {
	configs, err := s.memoryStore.ListSigningKeys(ctx)
	for _, config := range s.configs {
		config.CurrentKeyID = "rotated"
	}
	return configs, err
}

func TestReencryptSigningKeysDoesNotOverwriteConcurrentRotation(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newTestService(t)
	service.Cipher = rotatingCipher(t, 1, 1, 0, 0)
	if _, err := service.UpdateConfig(ctx, uuid.New(), true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ReencryptSigningKeys(ctx, rotatedStore{store}, rotatingCipher(t, 2, 2, 1, 1), false); err == nil {
		t.Fatal("a concurrently rotated key was overwritten")
	}
}
