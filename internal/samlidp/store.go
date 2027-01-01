package samlidp

import (
	"context"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GORMStore implements Store.
type GORMStore struct {
	DB *gorm.DB
}

// NewGORMStore creates the production SAML IdP store.
func NewGORMStore(db *gorm.DB) *GORMStore {
	return &GORMStore{DB: db}
}

func (s *GORMStore) GetConfig(ctx context.Context, applicationID uuid.UUID) (*models.SAMLIdPConfig, error) {
	var config models.SAMLIdPConfig
	err := s.DB.WithContext(ctx).Where("application_id = ?", applicationID).First(&config).Error
	if err != nil {
		return nil, err
	}
	return &config, nil
}

func (s *GORMStore) SaveConfig(ctx context.Context, config *models.SAMLIdPConfig) error {
	return s.DB.WithContext(ctx).Save(config).Error
}

func (s *GORMStore) ListServiceProviders(
	ctx context.Context,
	applicationID uuid.UUID,
) ([]models.SAMLServiceProvider, error) {
	var providers []models.SAMLServiceProvider
	err := s.DB.WithContext(ctx).
		Where("application_id = ?", applicationID).
		Order("name ASC, id ASC").
		Find(&providers).Error
	return providers, err
}

func (s *GORMStore) GetServiceProvider(
	ctx context.Context,
	applicationID, providerID uuid.UUID,
) (*models.SAMLServiceProvider, error) {
	var provider models.SAMLServiceProvider
	err := s.DB.WithContext(ctx).
		Where("application_id = ? AND id = ?", applicationID, providerID).
		First(&provider).Error
	if err != nil {
		return nil, err
	}
	return &provider, nil
}

func (s *GORMStore) GetServiceProviderByEntityID(
	ctx context.Context,
	applicationID uuid.UUID,
	entityID string,
) (*models.SAMLServiceProvider, error) {
	var provider models.SAMLServiceProvider
	err := s.DB.WithContext(ctx).
		Where("application_id = ? AND entity_id = ?", applicationID, entityID).
		First(&provider).Error
	if err != nil {
		return nil, err
	}
	return &provider, nil
}

func (s *GORMStore) CreateServiceProvider(ctx context.Context, provider *models.SAMLServiceProvider) error {
	return s.DB.WithContext(ctx).Create(provider).Error
}

func (s *GORMStore) SaveServiceProvider(ctx context.Context, provider *models.SAMLServiceProvider) error {
	return s.DB.WithContext(ctx).Save(provider).Error
}

func (s *GORMStore) DeleteServiceProvider(ctx context.Context, applicationID, providerID uuid.UUID) error {
	result := s.DB.WithContext(ctx).
		Where("application_id = ? AND id = ?", applicationID, providerID).
		Delete(&models.SAMLServiceProvider{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ListSigningKeys returns every configuration that holds an encrypted signing key.
func (s *GORMStore) ListSigningKeys(ctx context.Context) ([]models.SAMLIdPConfig, error) {
	var configs []models.SAMLIdPConfig
	err := s.DB.WithContext(ctx).
		Where("signing_key_enc IS NOT NULL AND length(signing_key_enc) > 0").
		Order("application_id ASC").
		Find(&configs).Error
	return configs, err
}

// UpdateSigningKeyEncryption implements SigningKeyStore. The key ID and version conditions
// keep a concurrent signing-key rotation from being overwritten with the old key.
func (s *GORMStore) UpdateSigningKeyEncryption(
	ctx context.Context,
	config models.SAMLIdPConfig,
	ciphertext []byte,
	version int16,
) (bool, error) {
	result := s.DB.WithContext(ctx).Model(&models.SAMLIdPConfig{}).
		Where("application_id = ? AND current_key_id = ? AND signing_key_key_version = ?",
			config.ApplicationID, config.CurrentKeyID, config.SigningKeyKeyVersion).
		Updates(map[string]interface{}{"signing_key_enc": ciphertext, "signing_key_key_version": version})
	return result.RowsAffected > 0, result.Error
}
