package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AIKeyStore is the persistence surface used by the AI keyring rotation tool. It covers both
// the deployment-wide ai_settings key and every organisation BYO key.
type AIKeyStore interface {
	LoadDeployment(ctx context.Context) (*models.AISettings, error)
	SaveDeployment(ctx context.Context, row *models.AISettings) error
	DistinctOrganizationKeyVersions(ctx context.Context) ([]int16, error)
	ListOrganizationSettingsByKeyVersion(ctx context.Context, version int16) ([]models.OrganizationAISettings, error)
	UpdateOrganizationKeyEncryption(ctx context.Context, organizationID uuid.UUID, ciphertext string, version int16) error
}

// GormAIKeyStore is the production AIKeyStore backed by ai_settings and
// organization_ai_settings.
type GormAIKeyStore struct {
	DB *gorm.DB
}

func NewGormAIKeyStore(db *gorm.DB) *GormAIKeyStore {
	return &GormAIKeyStore{DB: db}
}

func (s *GormAIKeyStore) LoadDeployment(ctx context.Context) (*models.AISettings, error) {
	var row models.AISettings
	err := s.DB.WithContext(ctx).Where("id = ?", models.AISettingsRowID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *GormAIKeyStore) SaveDeployment(ctx context.Context, row *models.AISettings) error {
	return s.DB.WithContext(ctx).Save(row).Error
}

func (s *GormAIKeyStore) DistinctOrganizationKeyVersions(ctx context.Context) ([]int16, error) {
	var versions []int16
	err := s.DB.WithContext(ctx).Model(&models.OrganizationAISettings{}).
		Where("api_key_enc <> ''").
		Distinct("api_key_key_version").
		Pluck("api_key_key_version", &versions).Error
	return versions, err
}

func (s *GormAIKeyStore) ListOrganizationSettingsByKeyVersion(ctx context.Context, version int16) ([]models.OrganizationAISettings, error) {
	var rows []models.OrganizationAISettings
	err := s.DB.WithContext(ctx).
		Where("api_key_enc <> '' AND api_key_key_version = ?", version).
		Order("organization_id ASC").Find(&rows).Error
	return rows, err
}

func (s *GormAIKeyStore) UpdateOrganizationKeyEncryption(ctx context.Context, organizationID uuid.UUID, ciphertext string, version int16) error {
	return s.DB.WithContext(ctx).Model(&models.OrganizationAISettings{}).
		Where("organization_id = ?", organizationID).
		Updates(map[string]interface{}{
			"api_key_enc":         ciphertext,
			"api_key_key_version": version,
		}).Error
}

// AIRekeyResult summarises one keyring rotation pass over deployment and organisation AI
// provider keys.
type AIRekeyResult struct {
	DeploymentMigrated          int
	DeploymentAlreadyCurrent    int
	OrganizationsMigrated       int
	OrganizationsAlreadyCurrent int
	DryRun                      bool
}

func reencryptAIKey(cipher *webhook.Cipher, encoded string, version int16) (string, int16, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", 0, fmt.Errorf("API key ciphertext is not valid base64: %w", err)
	}
	plaintext, err := cipher.Decrypt(decoded, version)
	if err != nil {
		return "", 0, fmt.Errorf("decrypt key version %d: %w", version, err)
	}
	encrypted, newVersion, err := cipher.Encrypt(plaintext)
	if err != nil {
		return "", 0, fmt.Errorf("encrypt with current key: %w", err)
	}
	verified, err := cipher.Decrypt(encrypted, newVersion)
	if err != nil || verified != plaintext {
		return "", 0, fmt.Errorf("re-encryption verification failed")
	}
	return base64.StdEncoding.EncodeToString(encrypted), newVersion, nil
}

// ReencryptAISecrets moves deployment and organisation AI provider keys to the cipher's
// current key version. Every changed value is decrypted, re-encrypted and round-trip
// verified before it is written; dry-run writes nothing and a second run is idempotent.
func ReencryptAISecrets(ctx context.Context, store AIKeyStore, cipher *webhook.Cipher, dryRun bool) (AIRekeyResult, error) {
	result := AIRekeyResult{DryRun: dryRun}
	if store == nil {
		return result, errors.New("AI key store is not available")
	}
	if cipher == nil || !cipher.Enabled() {
		return result, webhook.ErrEncryptionKeyMissing
	}

	deployment, err := store.LoadDeployment(ctx)
	if err != nil {
		return result, fmt.Errorf("load deployment AI settings: %w", err)
	}
	if deployment != nil && deployment.APIKeyEnc != "" {
		version := deployment.APIKeyKeyVersion
		if version == cipher.CurrentVersion() {
			result.DeploymentAlreadyCurrent = 1
		} else {
			if !cipher.CanDecryptVersion(version) {
				return result, fmt.Errorf("%w: deployment AI key uses key version %d, configured versions are %v",
					webhook.ErrUnknownKeyVersion, version, cipher.Versions())
			}
			encoded, newVersion, rekeyErr := reencryptAIKey(cipher, deployment.APIKeyEnc, version)
			if rekeyErr != nil {
				return result, fmt.Errorf("deployment AI key: %w", rekeyErr)
			}
			if !dryRun {
				deployment.APIKeyEnc = encoded
				deployment.APIKeyKeyVersion = newVersion
				if saveErr := store.SaveDeployment(ctx, deployment); saveErr != nil {
					return result, fmt.Errorf("save deployment AI key: %w", saveErr)
				}
			}
			result.DeploymentMigrated = 1
		}
	}

	versions, err := store.DistinctOrganizationKeyVersions(ctx)
	if err != nil {
		return result, fmt.Errorf("read organisation AI key versions: %w", err)
	}
	for _, version := range versions {
		rows, listErr := store.ListOrganizationSettingsByKeyVersion(ctx, version)
		if listErr != nil {
			return result, fmt.Errorf("list organisation AI keys on key version %d: %w", version, listErr)
		}
		if version == cipher.CurrentVersion() {
			result.OrganizationsAlreadyCurrent += len(rows)
			continue
		}
		if !cipher.CanDecryptVersion(version) {
			return result, fmt.Errorf("%w: organisation AI keys use key version %d, configured versions are %v",
				webhook.ErrUnknownKeyVersion, version, cipher.Versions())
		}
		for i := range rows {
			row := rows[i]
			encoded, newVersion, rekeyErr := reencryptAIKey(cipher, row.APIKeyEnc, version)
			if rekeyErr != nil {
				return result, fmt.Errorf("organisation AI key %s: %w", row.OrganizationID, rekeyErr)
			}
			if !dryRun {
				if updateErr := store.UpdateOrganizationKeyEncryption(ctx, row.OrganizationID, encoded, newVersion); updateErr != nil {
					return result, fmt.Errorf("organisation AI key %s: %w", row.OrganizationID, updateErr)
				}
			}
			result.OrganizationsMigrated++
		}
	}
	return result, nil
}
