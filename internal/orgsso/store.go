package orgsso

import (
	"errors"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store is the persistence seam for organisation SSO configuration. The GORM
// implementation is used in production; tests can use a small in-memory fake.
type Store interface {
	ListDomains(organizationID uuid.UUID) ([]models.OrganizationDomain, error)
	GetDomain(organizationID, domainID uuid.UUID) (*models.OrganizationDomain, error)
	CreateDomain(domain *models.OrganizationDomain) error
	MarkDomainVerified(domainID uuid.UUID, verifiedAt time.Time) error
	DeleteDomain(organizationID, domainID uuid.UUID) error
	DomainExists(domain string) (bool, error)
	VerifiedDomains(organizationID uuid.UUID) ([]string, error)
	IsVerifiedDomain(organizationID uuid.UUID, domain string) (bool, error)
	OrganizationIDForVerifiedDomain(domain string) (uuid.UUID, error)

	ListProviders(organizationID uuid.UUID) ([]models.OrganizationSSOProvider, error)
	GetProvider(organizationID, providerID uuid.UUID) (*models.OrganizationSSOProvider, error)
	GetProviderByID(providerID uuid.UUID) (*models.OrganizationSSOProvider, error)
	CreateProvider(provider *models.OrganizationSSOProvider) error
	UpdateProvider(provider *models.OrganizationSSOProvider) error
	DeleteProvider(organizationID, providerID uuid.UUID) error
	DistinctProviderSecretKeyVersions() ([]int16, error)
	ListProvidersBySecretKeyVersion(version int16) ([]models.OrganizationSSOProvider, error)
	UpdateProviderSecretEncryption(providerID uuid.UUID, ciphertext []byte, version int16) error
	OrganizationIDForApp(appID uuid.UUID) (uuid.UUID, error)
	AppBelongsToOrganization(organizationID, appID uuid.UUID) (bool, error)

	ListPolicies(organizationID uuid.UUID) ([]models.OrganizationSSOPolicy, error)
	UpsertPolicy(policy *models.OrganizationSSOPolicy) error
	DeletePolicy(organizationID, policyID uuid.UUID) error

	GetBranding(organizationID uuid.UUID) (*models.OrganizationSSOBranding, error)
	UpsertBranding(branding *models.OrganizationSSOBranding) error
	DeleteBranding(organizationID uuid.UUID) error
	OrganizationName(organizationID uuid.UUID) (string, error)

	TeamBelongsToOrganization(organizationID, teamID uuid.UUID) (bool, error)
}

// GormStore implements Store on PostgreSQL through GORM.
type GormStore struct {
	DB *gorm.DB
}

// NewGormStore creates the production store.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{DB: db} }

func (s *GormStore) ListDomains(organizationID uuid.UUID) ([]models.OrganizationDomain, error) {
	var domains []models.OrganizationDomain
	err := s.DB.Where("organization_id = ?", organizationID).Order("domain asc").Find(&domains).Error
	return domains, err
}

func (s *GormStore) GetDomain(organizationID, domainID uuid.UUID) (*models.OrganizationDomain, error) {
	var domain models.OrganizationDomain
	err := s.DB.Where("organization_id = ? AND id = ?", organizationID, domainID).First(&domain).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &domain, nil
}

func (s *GormStore) CreateDomain(domain *models.OrganizationDomain) error {
	return s.DB.Create(domain).Error
}

func (s *GormStore) MarkDomainVerified(domainID uuid.UUID, verifiedAt time.Time) error {
	return s.DB.Model(&models.OrganizationDomain{}).Where("id = ?", domainID).
		Update("verified_at", verifiedAt).Error
}

func (s *GormStore) DeleteDomain(organizationID, domainID uuid.UUID) error {
	return s.DB.Where("organization_id = ? AND id = ?", organizationID, domainID).
		Delete(&models.OrganizationDomain{}).Error
}

func (s *GormStore) DomainExists(domain string) (bool, error) {
	var count int64
	if err := s.DB.Model(&models.OrganizationDomain{}).Where("domain = ?", domain).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *GormStore) VerifiedDomains(organizationID uuid.UUID) ([]string, error) {
	var domains []string
	err := s.DB.Model(&models.OrganizationDomain{}).
		Where("organization_id = ? AND verified_at IS NOT NULL", organizationID).
		Order("domain asc").Pluck("domain", &domains).Error
	return domains, err
}

func (s *GormStore) IsVerifiedDomain(organizationID uuid.UUID, domain string) (bool, error) {
	var count int64
	err := s.DB.Model(&models.OrganizationDomain{}).
		Where("organization_id = ? AND domain = ? AND verified_at IS NOT NULL", organizationID, domain).
		Count(&count).Error
	return count > 0, err
}

func (s *GormStore) OrganizationIDForVerifiedDomain(domain string) (uuid.UUID, error) {
	var organizationIDStr string
	err := s.DB.Model(&models.OrganizationDomain{}).
		Where("domain = ? AND verified_at IS NOT NULL", domain).
		Select("organization_id").
		Scan(&organizationIDStr).Error
	if err != nil {
		return uuid.Nil, err
	}
	if organizationIDStr == "" {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return uuid.Parse(organizationIDStr)
}

func (s *GormStore) ListProviders(organizationID uuid.UUID) ([]models.OrganizationSSOProvider, error) {
	var providers []models.OrganizationSSOProvider
	err := s.DB.Where("organization_id = ?", organizationID).Order("name asc").Find(&providers).Error
	return providers, err
}

func (s *GormStore) GetProvider(organizationID, providerID uuid.UUID) (*models.OrganizationSSOProvider, error) {
	var provider models.OrganizationSSOProvider
	err := s.DB.Where("organization_id = ? AND id = ?", organizationID, providerID).First(&provider).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &provider, nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "23505")
}

func translateProviderWriteError(err error) error {
	if isUniqueViolation(err) {
		return ErrProviderNameTaken
	}
	return err
}

func (s *GormStore) CreateProvider(provider *models.OrganizationSSOProvider) error {
	return translateProviderWriteError(s.DB.Create(provider).Error)
}

func (s *GormStore) GetProviderByID(providerID uuid.UUID) (*models.OrganizationSSOProvider, error) {
	var provider models.OrganizationSSOProvider
	err := s.DB.Where("id = ?", providerID).First(&provider).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &provider, nil
}

func (s *GormStore) UpdateProvider(provider *models.OrganizationSSOProvider) error {
	return translateProviderWriteError(s.DB.Save(provider).Error)
}

func (s *GormStore) DeleteProvider(organizationID, providerID uuid.UUID) error {
	return s.DB.Where("organization_id = ? AND id = ?", organizationID, providerID).
		Delete(&models.OrganizationSSOProvider{}).Error
}

func (s *GormStore) DistinctProviderSecretKeyVersions() ([]int16, error) {
	var versions []int16
	err := s.DB.Model(&models.OrganizationSSOProvider{}).
		Where("oidc_client_secret_enc IS NOT NULL AND length(oidc_client_secret_enc) > 0").
		Distinct("oidc_client_secret_key_version").Pluck("oidc_client_secret_key_version", &versions).Error
	return versions, err
}

func (s *GormStore) ListProvidersBySecretKeyVersion(version int16) ([]models.OrganizationSSOProvider, error) {
	var providers []models.OrganizationSSOProvider
	err := s.DB.Where("oidc_client_secret_enc IS NOT NULL AND length(oidc_client_secret_enc) > 0 AND oidc_client_secret_key_version = ?", version).
		Order("created_at asc").Find(&providers).Error
	return providers, err
}

func (s *GormStore) UpdateProviderSecretEncryption(providerID uuid.UUID, ciphertext []byte, version int16) error {
	return s.DB.Model(&models.OrganizationSSOProvider{}).Where("id = ?", providerID).Updates(map[string]interface{}{
		"oidc_client_secret_enc":         ciphertext,
		"oidc_client_secret_key_version": version,
	}).Error
}

func (s *GormStore) OrganizationIDForApp(appID uuid.UUID) (uuid.UUID, error) {
	var organizationIDStr string
	if err := s.DB.Raw(`SELECT t.organization_id
		FROM applications a JOIN tenants t ON t.id = a.tenant_id
		WHERE a.id = ?`, appID).Scan(&organizationIDStr).Error; err != nil {
		return uuid.Nil, err
	}
	if organizationIDStr == "" {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return uuid.Parse(organizationIDStr)
}

func (s *GormStore) AppBelongsToOrganization(organizationID, appID uuid.UUID) (bool, error) {
	var count int64
	err := s.DB.Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).
		Count(&count).Error
	return count > 0, err
}

func (s *GormStore) ListPolicies(organizationID uuid.UUID) ([]models.OrganizationSSOPolicy, error) {
	var policies []models.OrganizationSSOPolicy
	err := s.DB.Where("organization_id = ?", organizationID).Order("app_id NULLS FIRST").Find(&policies).Error
	return policies, err
}

func (s *GormStore) UpsertPolicy(policy *models.OrganizationSSOPolicy) error {
	var existing models.OrganizationSSOPolicy
	query := s.DB.Where("organization_id = ?", policy.OrganizationID)
	if policy.AppID == nil {
		query = query.Where("app_id IS NULL")
	} else {
		query = query.Where("app_id = ?", *policy.AppID)
	}
	err := query.First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s.DB.Create(policy).Error
	}
	if err != nil {
		return err
	}
	existing.Mode = policy.Mode
	if err := s.DB.Save(&existing).Error; err != nil {
		return err
	}
	policy.ID = existing.ID
	policy.CreatedAt = existing.CreatedAt
	policy.UpdatedAt = existing.UpdatedAt
	return nil
}

func (s *GormStore) DeletePolicy(organizationID, policyID uuid.UUID) error {
	result := s.DB.Where("organization_id = ? AND id = ?", organizationID, policyID).
		Delete(&models.OrganizationSSOPolicy{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrPolicyNotFound
	}
	return nil
}

func (s *GormStore) TeamBelongsToOrganization(organizationID, teamID uuid.UUID) (bool, error) {
	var count int64
	err := s.DB.Model(&models.Team{}).
		Where("id = ? AND organization_id = ?", teamID, organizationID).Count(&count).Error
	return count > 0, err
}

func (s *GormStore) GetBranding(organizationID uuid.UUID) (*models.OrganizationSSOBranding, error) {
	var branding models.OrganizationSSOBranding
	err := s.DB.Where("organization_id = ?", organizationID).First(&branding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &branding, nil
}

func (s *GormStore) UpsertBranding(branding *models.OrganizationSSOBranding) error {
	return s.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "organization_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"display_name", "logo_url", "primary_color", "secondary_color", "updated_at"}),
	}).Create(branding).Error
}

func (s *GormStore) DeleteBranding(organizationID uuid.UUID) error {
	return s.DB.Where("organization_id = ?", organizationID).
		Delete(&models.OrganizationSSOBranding{}).Error
}

func (s *GormStore) OrganizationName(organizationID uuid.UUID) (string, error) {
	var name string
	if err := s.DB.Model(&models.Organization{}).
		Where("id = ?", organizationID).
		Pluck("name", &name).Error; err != nil {
		return "", err
	}
	if name == "" {
		return "", gorm.ErrRecordNotFound
	}
	return name, nil
}
