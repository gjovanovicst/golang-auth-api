package orgsso

import (
	"errors"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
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

	ListProviders(organizationID uuid.UUID) ([]models.OrganizationSSOProvider, error)
	GetProvider(organizationID, providerID uuid.UUID) (*models.OrganizationSSOProvider, error)
	GetProviderByID(providerID uuid.UUID) (*models.OrganizationSSOProvider, error)
	CreateProvider(provider *models.OrganizationSSOProvider) error
	UpdateProvider(provider *models.OrganizationSSOProvider) error
	DeleteProvider(organizationID, providerID uuid.UUID) error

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

func (s *GormStore) CreateProvider(provider *models.OrganizationSSOProvider) error {
	return s.DB.Create(provider).Error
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
	return s.DB.Save(provider).Error
}

func (s *GormStore) DeleteProvider(organizationID, providerID uuid.UUID) error {
	return s.DB.Where("organization_id = ? AND id = ?", organizationID, providerID).
		Delete(&models.OrganizationSSOProvider{}).Error
}

func (s *GormStore) TeamBelongsToOrganization(organizationID, teamID uuid.UUID) (bool, error) {
	var count int64
	err := s.DB.Model(&models.Team{}).
		Where("id = ? AND organization_id = ?", teamID, organizationID).Count(&count).Error
	return count > 0, err
}
