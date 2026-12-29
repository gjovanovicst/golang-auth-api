package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type memoryAIKeyStore struct {
	deployment *models.AISettings
	orgs       map[uuid.UUID]*models.OrganizationAISettings
}

func (s *memoryAIKeyStore) LoadDeployment(context.Context) (*models.AISettings, error) {
	if s.deployment == nil {
		return nil, nil
	}
	copyRow := *s.deployment
	return &copyRow, nil
}

func (s *memoryAIKeyStore) SaveDeployment(_ context.Context, row *models.AISettings) error {
	copyRow := *row
	s.deployment = &copyRow
	return nil
}

func (s *memoryAIKeyStore) DistinctOrganizationKeyVersions(context.Context) ([]int16, error) {
	seen := map[int16]bool{}
	var versions []int16
	for _, row := range s.orgs {
		if row.APIKeyEnc != "" && !seen[row.APIKeyKeyVersion] {
			seen[row.APIKeyKeyVersion] = true
			versions = append(versions, row.APIKeyKeyVersion)
		}
	}
	return versions, nil
}

func (s *memoryAIKeyStore) ListOrganizationSettingsByKeyVersion(_ context.Context, version int16) ([]models.OrganizationAISettings, error) {
	var rows []models.OrganizationAISettings
	for _, row := range s.orgs {
		if row.APIKeyEnc != "" && row.APIKeyKeyVersion == version {
			rows = append(rows, *row)
		}
	}
	return rows, nil
}

func (s *memoryAIKeyStore) UpdateOrganizationKeyEncryption(_ context.Context, organizationID uuid.UUID, ciphertext string, version int16) error {
	if row := s.orgs[organizationID]; row != nil {
		row.APIKeyEnc = ciphertext
		row.APIKeyKeyVersion = version
	}
	return nil
}

func rotatingTestCipher(t *testing.T, oldKey, newKey string, current int16) (*webhook.Cipher, *webhook.Cipher) {
	t.Helper()
	oldCipher, err := webhook.NewRotatingCipher(oldKey, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	newCipher, err := webhook.NewRotatingCipher(newKey, current, oldKey, 1)
	if err != nil {
		t.Fatal(err)
	}
	return oldCipher, newCipher
}

func TestReencryptAISecretsDeploymentAndOrganisations(t *testing.T) {
	ctx := context.Background()
	oldKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32))
	newKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	oldCipher, newCipher := rotatingTestCipher(t, oldKey, newKey, 2)
	deploymentCiphertext, version, err := oldCipher.Encrypt("deployment-ai-key")
	if err != nil {
		t.Fatal(err)
	}
	orgCiphertext, orgVersion, err := oldCipher.Encrypt("organisation-ai-key")
	if err != nil {
		t.Fatal(err)
	}
	orgID := uuid.New()
	store := &memoryAIKeyStore{
		deployment: &models.AISettings{ID: models.AISettingsRowID, APIKeyEnc: base64.StdEncoding.EncodeToString(deploymentCiphertext), APIKeyKeyVersion: version},
		orgs: map[uuid.UUID]*models.OrganizationAISettings{
			orgID: {OrganizationID: orgID, APIKeyEnc: base64.StdEncoding.EncodeToString(orgCiphertext), APIKeyKeyVersion: orgVersion},
		},
	}
	dryRun, err := ReencryptAISecrets(ctx, store, newCipher, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.DeploymentMigrated != 1 || dryRun.OrganizationsMigrated != 1 || store.deployment.APIKeyKeyVersion != 1 || store.orgs[orgID].APIKeyKeyVersion != 1 {
		t.Fatalf("dry run mutated state: %+v", dryRun)
	}
	applied, err := ReencryptAISecrets(ctx, store, newCipher, false)
	if err != nil {
		t.Fatal(err)
	}
	if applied.DeploymentMigrated != 1 || applied.OrganizationsMigrated != 1 || store.deployment.APIKeyKeyVersion != 2 || store.orgs[orgID].APIKeyKeyVersion != 2 {
		t.Fatalf("apply result/storage mismatch: %+v", applied)
	}
	for name, encoded := range map[string]string{"deployment": store.deployment.APIKeyEnc, "organisation": store.orgs[orgID].APIKeyEnc} {
		decoded, decodeErr := base64.StdEncoding.DecodeString(encoded)
		if decodeErr != nil {
			t.Fatalf("%s base64: %v", name, decodeErr)
		}
		plaintext, decryptErr := newCipher.Decrypt(decoded, 2)
		if decryptErr != nil || !strings.HasSuffix(plaintext, "-ai-key") {
			t.Fatalf("%s decrypt=(%q,%v)", name, plaintext, decryptErr)
		}
	}
	again, err := ReencryptAISecrets(ctx, store, newCipher, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.DeploymentMigrated != 0 || again.OrganizationsMigrated != 0 || again.DeploymentAlreadyCurrent != 1 || again.OrganizationsAlreadyCurrent != 1 {
		t.Fatalf("second run not idempotent: %+v", again)
	}

	store.deployment.APIKeyKeyVersion = 9
	if _, err := ReencryptAISecrets(ctx, store, newCipher, true); !errors.Is(err, webhook.ErrUnknownKeyVersion) {
		t.Fatalf("unknown deployment key version err=%v", err)
	}
	store.deployment.APIKeyKeyVersion = 1
	store.deployment.APIKeyEnc = "not-base64"
	if _, err := ReencryptAISecrets(ctx, store, newCipher, true); err == nil || !strings.Contains(err.Error(), "base64") {
		t.Fatalf("corrupt key error=%v", err)
	}
	if _, err := ReencryptAISecrets(ctx, &memoryAIKeyStore{}, nil, false); err == nil || !errors.Is(err, webhook.ErrEncryptionKeyMissing) {
		t.Fatalf("missing cipher error=%v", err)
	}
}
