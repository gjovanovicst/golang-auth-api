// Package samlidp implements the application-scoped SAML 2.0 identity-provider
// foundation. The v2.6 foundation slice owns app configuration, signing-key metadata and
// registered service providers; the browser SSO/SLO assertion flow is delivered separately.
package samlidp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	NameIDPersistent = "persistent"
	NameIDEmail      = "emailAddress"
	NameIDTransient  = "transient"

	defaultPreviousKeyRetention = 24 * time.Hour
	maxServiceProviderMetadata  = 1 << 20
)

var (
	// ErrNotFound means no SAML IdP configuration or service provider exists.
	ErrNotFound = errors.New("saml idp: not found")
	// ErrConflict means an SP entity ID is already registered for this application.
	ErrConflict = errors.New("saml idp: service provider already exists")
	// ErrValidation marks invalid admin input.
	ErrValidation = errors.New("saml idp: validation")
	// ErrNotEnabled means the application has no enabled SAML IdP configuration.
	ErrNotEnabled = errors.New("saml idp: not enabled")
	// ErrEncryptionUnavailable means the signing key cannot be encrypted/decrypted.
	ErrEncryptionUnavailable = errors.New("saml idp: signing-key encryption is not configured")
)

// Store persists SAML IdP configuration and service-provider registrations.
type Store interface {
	GetConfig(ctx context.Context, applicationID uuid.UUID) (*models.SAMLIdPConfig, error)
	SaveConfig(ctx context.Context, config *models.SAMLIdPConfig) error
	ListServiceProviders(ctx context.Context, applicationID uuid.UUID) ([]models.SAMLServiceProvider, error)
	GetServiceProvider(ctx context.Context, applicationID, providerID uuid.UUID) (*models.SAMLServiceProvider, error)
	GetServiceProviderByEntityID(ctx context.Context, applicationID uuid.UUID, entityID string) (*models.SAMLServiceProvider, error)
	CreateServiceProvider(ctx context.Context, provider *models.SAMLServiceProvider) error
	SaveServiceProvider(ctx context.Context, provider *models.SAMLServiceProvider) error
	DeleteServiceProvider(ctx context.Context, applicationID, providerID uuid.UUID) error
}

// Service handles SAML IdP configuration, metadata and SP registration.
type Service struct {
	Store                Store
	Cipher               *webhook.Cipher
	PublicURL            string
	AllowInsecureSPURLs  bool
	Now                  func() time.Time
	PreviousKeyRetention time.Duration
}

// NewService creates the SAML IdP service. Cipher may be nil; enabling/rotating keys then
// fails closed with ErrEncryptionUnavailable rather than storing a plaintext private key.
func NewService(store Store, cipher *webhook.Cipher, publicURL string) *Service {
	return &Service{
		Store:                store,
		Cipher:               cipher,
		PublicURL:            strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		PreviousKeyRetention: defaultPreviousKeyRetention,
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) metadataURL(applicationID uuid.UUID) string {
	return strings.TrimRight(s.PublicURL, "/") + "/saml/idp/" + applicationID.String() + "/metadata"
}

func (s *Service) ssoURL(applicationID uuid.UUID) string {
	return strings.TrimRight(s.PublicURL, "/") + "/saml/idp/" + applicationID.String() + "/sso"
}

func (s *Service) sloURL(applicationID uuid.UUID) string {
	return strings.TrimRight(s.PublicURL, "/") + "/saml/idp/" + applicationID.String() + "/slo"
}

// MetadataURL is the public metadata URL (and default entity ID) for an application.
func (s *Service) MetadataURL(applicationID uuid.UUID) string {
	return s.metadataURL(applicationID)
}

// SSOURL is the public SAML SSO endpoint for an application.
func (s *Service) SSOURL(applicationID uuid.UUID) string {
	return s.ssoURL(applicationID)
}

// SLOURL is the public SAML SLO endpoint for an application.
func (s *Service) SLOURL(applicationID uuid.UUID) string {
	return s.sloURL(applicationID)
}

// EffectiveEntityID returns the configured entity ID or the metadata URL default.
func (s *Service) EffectiveEntityID(config *models.SAMLIdPConfig, applicationID uuid.UUID) string {
	if config != nil && strings.TrimSpace(config.EntityID) != "" {
		return strings.TrimSpace(config.EntityID)
	}
	return s.metadataURL(applicationID)
}

func validateEntityID(raw string, allowInsecure bool) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("%w: entity_id must be an absolute URL", ErrValidation)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && allowInsecure && isLoopbackHost(parsed.Hostname()) {
		return nil
	}
	return fmt.Errorf("%w: entity_id must use https (or http on a loopback host in development)", ErrValidation)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	// Avoid resolving names here; loopback literals are enough for the development
	// exception. 127.0.0.0/8 and ::1 are accepted.
	if host == "::1" || strings.HasPrefix(host, "127.") {
		return true
	}
	return false
}

func validateSPURL(raw string, allowInsecure bool, field string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("%w: %s must be an absolute URL", ErrValidation, field)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && allowInsecure && isLoopbackHost(parsed.Hostname()) {
		return nil
	}
	return fmt.Errorf("%w: %s must use https (or http on a loopback host in development)", ErrValidation, field)
}

func normalizeNameIDFormat(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	switch value {
	case "", NameIDPersistent, "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent":
		return NameIDPersistent, nil
	case NameIDEmail, "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress":
		return NameIDEmail, nil
	case NameIDTransient, "urn:oasis:names:tc:SAML:2.0:nameid-format:transient":
		return NameIDTransient, nil
	default:
		return "", fmt.Errorf("%w: unsupported name_id_format %q", ErrValidation, raw)
	}
}

var allowedAttributeKeys = map[string]bool{
	"email":      true,
	"givenName":  true,
	"familyName": true,
	"name":       true,
}

func defaultAttributeMapping() map[string]string {
	return map[string]string{
		"email":      "email",
		"givenName":  "givenName",
		"familyName": "familyName",
		"name":       "name",
	}
}

func normalizeAttributeMapping(raw map[string]string) (map[string]string, error) {
	if len(raw) == 0 {
		return defaultAttributeMapping(), nil
	}
	cleaned := make(map[string]string, len(raw))
	for key, value := range raw {
		if !allowedAttributeKeys[key] {
			return nil, fmt.Errorf("%w: unsupported attribute mapping key %q", ErrValidation, key)
		}
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 200 {
			return nil, fmt.Errorf("%w: attribute mapping value for %q is invalid", ErrValidation, key)
		}
		cleaned[key] = value
	}
	return cleaned, nil
}

func attributeMappingJSON(raw map[string]string) (datatypes.JSON, error) {
	cleaned, err := normalizeAttributeMapping(raw)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: attribute mapping cannot be encoded", ErrValidation)
	}
	return datatypes.JSON(encoded), nil
}

// GetConfig returns the application's SAML IdP configuration. A missing configuration is
// represented as (nil, nil) so admin reads can show a disabled, not-yet-created state.
func (s *Service) GetConfig(ctx context.Context, applicationID uuid.UUID) (*models.SAMLIdPConfig, error) {
	config, err := s.Store.GetConfig(ctx, applicationID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return config, nil
}

// UpdateConfig enables/disables SAML IdP for an application and optionally sets a custom
// entity ID. Enabling a previously keyless configuration generates its first signing key.
func (s *Service) UpdateConfig(
	ctx context.Context,
	applicationID uuid.UUID,
	enabled bool,
	entityID string,
) (*models.SAMLIdPConfig, error) {
	config, err := s.GetConfig(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	if config == nil {
		config = &models.SAMLIdPConfig{ApplicationID: applicationID}
	}
	entityID = strings.TrimSpace(entityID)
	if entityID != "" {
		if err := validateEntityID(entityID, s.AllowInsecureSPURLs); err != nil {
			return nil, err
		}
	}
	config.Enabled = enabled
	config.EntityID = entityID

	if enabled && len(config.SigningKeyEnc) == 0 {
		material, err := s.generateKeyMaterial()
		if err != nil {
			return nil, err
		}
		if err := s.applyKeyMaterial(config, material); err != nil {
			return nil, err
		}
	}
	if err := s.Store.SaveConfig(ctx, config); err != nil {
		return nil, err
	}
	return config, nil
}

// RotateKey creates a new signing key/certificate and retains the previous certificate
// only for the bounded metadata overlap window.
func (s *Service) RotateKey(ctx context.Context, applicationID uuid.UUID) (*models.SAMLIdPConfig, error) {
	config, err := s.GetConfig(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, ErrNotFound
	}
	material, err := s.generateKeyMaterial()
	if err != nil {
		return nil, err
	}
	if config.CurrentCertificatePEM != "" {
		config.PreviousCertificatePEM = config.CurrentCertificatePEM
		config.PreviousKeyID = config.CurrentKeyID
		retireAt := s.now().Add(s.retention())
		config.PreviousKeyRetireAt = &retireAt
	}
	if err := s.applyKeyMaterial(config, material); err != nil {
		return nil, err
	}
	if err := s.Store.SaveConfig(ctx, config); err != nil {
		return nil, err
	}
	return config, nil
}

func (s *Service) retention() time.Duration {
	if s.PreviousKeyRetention > 0 {
		return s.PreviousKeyRetention
	}
	return defaultPreviousKeyRetention
}

// ServiceProviderInput is the validated input for creating or updating an SP registration.
type ServiceProviderInput struct {
	Name             string
	EntityID         string
	ACSURL           string
	SLOURL           string
	NameIDFormat     string
	AttributeMapping map[string]string
	Enabled          *bool
	MetadataXML      string
}

// ListServiceProviders lists all registered SPs of an application.
func (s *Service) ListServiceProviders(ctx context.Context, applicationID uuid.UUID) ([]models.SAMLServiceProvider, error) {
	return s.Store.ListServiceProviders(ctx, applicationID)
}

// GetServiceProvider returns one registered SP for an application.
func (s *Service) GetServiceProvider(
	ctx context.Context,
	applicationID uuid.UUID,
	providerID uuid.UUID,
) (*models.SAMLServiceProvider, error) {
	provider, err := s.Store.GetServiceProvider(ctx, applicationID, providerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return provider, nil
}

// GetServiceProviderByEntityID resolves one SP registration by its SAML entity ID.
func (s *Service) GetServiceProviderByEntityID(
	ctx context.Context,
	applicationID uuid.UUID,
	entityID string,
) (*models.SAMLServiceProvider, error) {
	provider, err := s.Store.GetServiceProviderByEntityID(ctx, applicationID, entityID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return provider, nil
}

// CreateServiceProvider registers a new SAML service provider. Either valid SP metadata
// or explicit entity/ACS values are required.
func (s *Service) CreateServiceProvider(
	ctx context.Context,
	applicationID uuid.UUID,
	input ServiceProviderInput,
) (*models.SAMLServiceProvider, error) {
	provider, err := s.buildServiceProvider(ctx, applicationID, nil, input)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CreateServiceProvider(ctx, provider); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return provider, nil
}

// UpdateServiceProvider replaces the mutable fields of an existing SP registration.
func (s *Service) UpdateServiceProvider(
	ctx context.Context,
	applicationID, providerID uuid.UUID,
	input ServiceProviderInput,
) (*models.SAMLServiceProvider, error) {
	existing, err := s.GetServiceProvider(ctx, applicationID, providerID)
	if err != nil {
		return nil, err
	}
	provider, err := s.buildServiceProvider(ctx, applicationID, existing, input)
	if err != nil {
		return nil, err
	}
	if err := s.Store.SaveServiceProvider(ctx, provider); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return provider, nil
}

func (s *Service) buildServiceProvider(
	ctx context.Context,
	applicationID uuid.UUID,
	existing *models.SAMLServiceProvider,
	input ServiceProviderInput,
) (*models.SAMLServiceProvider, error) {
	provider := &models.SAMLServiceProvider{
		ID:            uuid.New(),
		ApplicationID: applicationID,
	}
	if existing != nil {
		*provider = *existing
	}

	provider.Name = strings.TrimSpace(input.Name)
	if provider.Name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrValidation)
	}

	metadataXML := strings.TrimSpace(input.MetadataXML)
	var parsed *spMetadata
	if metadataXML != "" {
		parsedMetadata, err := parseSPMetadata(metadataXML)
		if err != nil {
			return nil, err
		}
		parsed = parsedMetadata
	}

	entityID := strings.TrimSpace(input.EntityID)
	acsURL := strings.TrimSpace(input.ACSURL)
	sloURL := strings.TrimSpace(input.SLOURL)
	if parsed != nil {
		if entityID != "" && entityID != parsed.EntityID {
			return nil, fmt.Errorf("%w: entity_id does not match SP metadata", ErrValidation)
		}
		if acsURL != "" && acsURL != parsed.ACSURL {
			return nil, fmt.Errorf("%w: acs_url does not match SP metadata", ErrValidation)
		}
		if sloURL != "" && parsed.SLOURL != "" && sloURL != parsed.SLOURL {
			return nil, fmt.Errorf("%w: slo_url does not match SP metadata", ErrValidation)
		}
		entityID, acsURL = parsed.EntityID, parsed.ACSURL
		if parsed.SLOURL != "" {
			sloURL = parsed.SLOURL
		}
	} else if existing != nil {
		if entityID == "" {
			entityID = existing.EntityID
		}
		if acsURL == "" {
			acsURL = existing.ACSURL
		}
		if sloURL == "" {
			sloURL = existing.SLOURL
		}
		if entityID != existing.EntityID || acsURL != existing.ACSURL || sloURL != existing.SLOURL {
			// The old imported metadata no longer describes this registration.
			provider.MetadataXML = ""
			provider.SigningCertificates = datatypes.JSON([]byte("[]"))
		}
	}

	if entityID == "" {
		return nil, fmt.Errorf("%w: entity_id is required", ErrValidation)
	}
	if acsURL == "" {
		return nil, fmt.Errorf("%w: acs_url is required", ErrValidation)
	}
	if err := validateSPURL(acsURL, s.AllowInsecureSPURLs, "acs_url"); err != nil {
		return nil, err
	}
	if sloURL != "" {
		if err := validateSPURL(sloURL, s.AllowInsecureSPURLs, "slo_url"); err != nil {
			return nil, err
		}
	}

	nameIDFormat, err := normalizeNameIDFormat(input.NameIDFormat)
	if err != nil {
		return nil, err
	}
	mapping, err := attributeMappingJSON(input.AttributeMapping)
	if err != nil {
		return nil, err
	}

	if parsed != nil {
		provider.MetadataXML = metadataXML
		encodedCerts, marshalErr := json.Marshal(parsed.SigningCertificates)
		if marshalErr != nil {
			return nil, fmt.Errorf("%w: SP signing certificates cannot be encoded", ErrValidation)
		}
		provider.SigningCertificates = datatypes.JSON(encodedCerts)
	} else if provider.MetadataXML == "" {
		provider.SigningCertificates = datatypes.JSON([]byte("[]"))
	}

	provider.EntityID = entityID
	provider.ACSURL = acsURL
	provider.SLOURL = sloURL
	provider.NameIDFormat = nameIDFormat
	provider.AttributeMapping = mapping
	if input.Enabled != nil {
		provider.Enabled = *input.Enabled
	} else if existing == nil {
		provider.Enabled = true
	}

	return provider, nil
}

// DeleteServiceProvider removes one SP registration from an application.
func (s *Service) DeleteServiceProvider(ctx context.Context, applicationID, providerID uuid.UUID) error {
	if _, err := s.GetServiceProvider(ctx, applicationID, providerID); err != nil {
		return err
	}
	return s.Store.DeleteServiceProvider(ctx, applicationID, providerID)
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "unique constraint") || strings.Contains(msg, "23505")
}
