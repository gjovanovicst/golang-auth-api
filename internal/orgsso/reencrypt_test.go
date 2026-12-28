package orgsso

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func TestReencryptOIDCProviderSecrets(t *testing.T) {
	oldKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	newKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	oldCipher, err := webhook.NewRotatingCipher(oldKey, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, version, err := oldCipher.Encrypt("old-client-secret")
	if err != nil {
		t.Fatal(err)
	}
	store := newMemStore()
	provider := &models.OrganizationSSOProvider{
		ID: uuid.New(), OrganizationID: uuid.New(), Kind: KindOIDC, Name: "Corp IdP",
		OIDCClientSecretEnc: encrypted, OIDCClientSecretKeyVer: version,
	}
	store.providers[provider.ID] = provider
	currentAndPrevious, err := webhook.NewRotatingCipher(newKey, 2, oldKey, 1)
	if err != nil {
		t.Fatal(err)
	}

	dryRun, err := ReencryptOIDCProviderSecrets(store, currentAndPrevious, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.Migrated != 1 || provider.OIDCClientSecretKeyVer != 1 {
		t.Fatalf("dry run=%+v version=%d, want no write", dryRun, provider.OIDCClientSecretKeyVer)
	}
	applied, err := ReencryptOIDCProviderSecrets(store, currentAndPrevious, false)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Migrated != 1 || provider.OIDCClientSecretKeyVer != 2 {
		t.Fatalf("applied=%+v version=%d", applied, provider.OIDCClientSecretKeyVer)
	}
	secret, err := currentAndPrevious.Decrypt(provider.OIDCClientSecretEnc, provider.OIDCClientSecretKeyVer)
	if err != nil || secret != "old-client-secret" {
		t.Fatalf("decrypt after rotation=(%q,%v)", secret, err)
	}
	again, err := ReencryptOIDCProviderSecrets(store, currentAndPrevious, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Migrated != 0 || again.AlreadyCurrent != 1 {
		t.Fatalf("second run=%+v, want already current", again)
	}
	if _, err := ReencryptOIDCProviderSecrets(store, nil, false); err == nil || !strings.Contains(err.Error(), "encryption") {
		t.Fatalf("missing cipher error=%v", err)
	}
}
