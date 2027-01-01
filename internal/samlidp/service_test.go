package samlidp

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memoryStore struct {
	configs   map[uuid.UUID]*models.SAMLIdPConfig
	providers map[uuid.UUID][]models.SAMLServiceProvider
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		configs:   map[uuid.UUID]*models.SAMLIdPConfig{},
		providers: map[uuid.UUID][]models.SAMLServiceProvider{},
	}
}

func (s *memoryStore) GetConfig(_ context.Context, appID uuid.UUID) (*models.SAMLIdPConfig, error) {
	config, ok := s.configs[appID]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return config, nil
}

func (s *memoryStore) SaveConfig(_ context.Context, config *models.SAMLIdPConfig) error {
	s.configs[config.ApplicationID] = config
	return nil
}

func (s *memoryStore) ListServiceProviders(_ context.Context, appID uuid.UUID) ([]models.SAMLServiceProvider, error) {
	return append([]models.SAMLServiceProvider(nil), s.providers[appID]...), nil
}

func (s *memoryStore) GetServiceProvider(_ context.Context, appID, providerID uuid.UUID) (*models.SAMLServiceProvider, error) {
	for index := range s.providers[appID] {
		if s.providers[appID][index].ID == providerID {
			provider := s.providers[appID][index]
			return &provider, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *memoryStore) GetServiceProviderByEntityID(_ context.Context, appID uuid.UUID, entityID string) (*models.SAMLServiceProvider, error) {
	for index := range s.providers[appID] {
		if s.providers[appID][index].EntityID == entityID {
			provider := s.providers[appID][index]
			return &provider, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *memoryStore) CreateServiceProvider(_ context.Context, provider *models.SAMLServiceProvider) error {
	for _, existing := range s.providers[provider.ApplicationID] {
		if existing.EntityID == provider.EntityID {
			return errors.New("duplicate key value violates unique constraint")
		}
	}
	s.providers[provider.ApplicationID] = append(s.providers[provider.ApplicationID], *provider)
	return nil
}

func (s *memoryStore) SaveServiceProvider(_ context.Context, provider *models.SAMLServiceProvider) error {
	for index := range s.providers[provider.ApplicationID] {
		if s.providers[provider.ApplicationID][index].ID == provider.ID {
			for _, existing := range s.providers[provider.ApplicationID] {
				if existing.ID != provider.ID && existing.EntityID == provider.EntityID {
					return errors.New("duplicate key value violates unique constraint")
				}
			}
			s.providers[provider.ApplicationID][index] = *provider
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (s *memoryStore) DeleteServiceProvider(_ context.Context, appID, providerID uuid.UUID) error {
	for index := range s.providers[appID] {
		if s.providers[appID][index].ID == providerID {
			s.providers[appID] = append(s.providers[appID][:index], s.providers[appID][index+1:]...)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (s *memoryStore) ListSigningKeys(context.Context) ([]models.SAMLIdPConfig, error) {
	var configs []models.SAMLIdPConfig
	for _, config := range s.configs {
		configs = append(configs, *config)
	}
	return configs, nil
}

func (s *memoryStore) UpdateSigningKeyEncryption(
	_ context.Context, config models.SAMLIdPConfig, ciphertext []byte, version int16,
) (bool, error) {
	stored := s.configs[config.ApplicationID]
	if stored == nil || stored.CurrentKeyID != config.CurrentKeyID || stored.SigningKeyKeyVersion != config.SigningKeyKeyVersion {
		return false, nil
	}
	stored.SigningKeyEnc, stored.SigningKeyKeyVersion = ciphertext, version
	return true, nil
}

func newTestService(t *testing.T) (*Service, *memoryStore, time.Time) {
	t.Helper()
	cipher, err := webhook.NewCipher(base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	store := newMemoryStore()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	service := NewService(store, cipher, "https://auth.example.test")
	service.Now = func() time.Time { return now }
	service.PreviousKeyRetention = time.Hour
	return service, store, now
}

func TestMetadataLifecycleAndRotationOverlap(t *testing.T) {
	service, _, now := newTestService(t)
	ctx := context.Background()
	appID := uuid.New()

	config, err := service.UpdateConfig(ctx, appID, true, "")
	if err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if !config.Enabled || config.CurrentKeyID == "" || config.CurrentCertificatePEM == "" {
		t.Fatalf("config = %+v", config)
	}
	if config.SigningKeyEnc == nil {
		t.Fatal("signing key was not encrypted")
	}
	if strings.Contains(string(config.SigningKeyEnc), "PRIVATE KEY") {
		t.Fatal("stored signing key is plaintext")
	}

	metadata, err := service.Metadata(ctx, appID)
	if err != nil {
		t.Fatalf("Metadata: %v", err)
	}
	if strings.Contains(string(metadata), "PRIVATE KEY") {
		t.Fatal("metadata leaked private key material")
	}
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal(metadata, &descriptor); err != nil {
		t.Fatalf("parse metadata: %v", err)
	}
	if descriptor.EntityID != service.MetadataURL(appID) {
		t.Fatalf("metadata entityID = %q, want %q", descriptor.EntityID, service.MetadataURL(appID))
	}
	if len(descriptor.IDPSSODescriptors) != 1 {
		t.Fatalf("IdP descriptors = %d", len(descriptor.IDPSSODescriptors))
	}
	idp := descriptor.IDPSSODescriptors[0]
	if len(idp.SingleSignOnServices) == 0 || idp.SingleSignOnServices[0].Location != service.SSOURL(appID) {
		t.Fatalf("SSO services = %+v", idp.SingleSignOnServices)
	}
	if len(idp.SingleLogoutServices) == 0 || idp.SingleLogoutServices[0].Location != service.SLOURL(appID) {
		t.Fatalf("SLO services = %+v", idp.SingleLogoutServices)
	}
	if got := len(idp.KeyDescriptors); got != 2 {
		t.Fatalf("initial signing/encryption key descriptors = %d, want 2", got)
	}

	rotated, err := service.RotateKey(ctx, appID)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if rotated.PreviousKeyID == "" || rotated.PreviousCertificatePEM == "" || rotated.PreviousKeyRetireAt == nil {
		t.Fatalf("rotated config missing previous key overlap: %+v", rotated)
	}
	metadata, err = service.Metadata(ctx, appID)
	if err != nil {
		t.Fatalf("Metadata after rotation: %v", err)
	}
	var rotatedDescriptor saml.EntityDescriptor
	if err := xml.Unmarshal(metadata, &rotatedDescriptor); err != nil {
		t.Fatalf("parse rotated metadata: %v", err)
	}
	if got := len(rotatedDescriptor.IDPSSODescriptors[0].KeyDescriptors); got != 3 {
		t.Fatalf("overlap key descriptors = %d, want 3", got)
	}

	service.Now = func() time.Time { return now.Add(2 * time.Hour) }
	metadata, err = service.Metadata(ctx, appID)
	if err != nil {
		t.Fatalf("Metadata after overlap: %v", err)
	}
	var retiredDescriptor saml.EntityDescriptor
	if err := xml.Unmarshal(metadata, &retiredDescriptor); err != nil {
		t.Fatalf("parse retired metadata: %v", err)
	}
	if got := len(retiredDescriptor.IDPSSODescriptors[0].KeyDescriptors); got != 2 {
		t.Fatalf("retired overlap key descriptors = %d, want 2", got)
	}

	if _, err := service.UpdateConfig(ctx, appID, false, ""); err != nil {
		t.Fatalf("disable config: %v", err)
	}
	if _, err := service.Metadata(ctx, appID); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("disabled metadata error = %v, want ErrNotEnabled", err)
	}
}

func TestSigningKeyRequiresEncryption(t *testing.T) {
	service := NewService(newMemoryStore(), nil, "https://auth.example.test")
	if _, err := service.UpdateConfig(context.Background(), uuid.New(), true, ""); !errors.Is(err, ErrEncryptionUnavailable) {
		t.Fatalf("enabling without a cipher error = %v, want ErrEncryptionUnavailable", err)
	}
}

func TestConfigEntityIDValidation(t *testing.T) {
	service, _, _ := newTestService(t)
	appID := uuid.New()
	if _, err := service.UpdateConfig(context.Background(), appID, true, "not-a-url"); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid entity ID error = %v", err)
	}
	config, err := service.UpdateConfig(context.Background(), appID, true, "https://idp.example.test/entity")
	if err != nil {
		t.Fatalf("custom entity ID: %v", err)
	}
	if got := service.EffectiveEntityID(config, appID); got != "https://idp.example.test/entity" {
		t.Fatalf("entity ID = %q", got)
	}
	metadata, err := service.Metadata(context.Background(), appID)
	if err != nil {
		t.Fatalf("Metadata with custom entity ID: %v", err)
	}
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal(metadata, &descriptor); err != nil {
		t.Fatalf("parse custom-entity metadata: %v", err)
	}
	if descriptor.EntityID != "https://idp.example.test/entity" {
		t.Fatalf("metadata entity ID = %q, want custom entity ID", descriptor.EntityID)
	}
}

func TestServiceProviderMetadataValidation(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	appID := uuid.New()
	material, err := service.generateKeyMaterial()
	if err != nil {
		t.Fatalf("generate test certificate: %v", err)
	}
	cert := base64.StdEncoding.EncodeToString(material.Cert.Raw)
	metadataXML := fmt.Sprintf(`<EntityDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata" entityID="https://sp.example.test/entity">
  <SPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
    <KeyDescriptor use="signing"><ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:X509Data><ds:X509Certificate>%s</ds:X509Certificate></ds:X509Data></ds:KeyInfo></KeyDescriptor>
    <SingleLogoutService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://sp.example.test/slo"/>
    <AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://sp.example.test/acs" index="0"/>
  </SPSSODescriptor>
</EntityDescriptor>`, cert)

	provider, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name:        "Test SP",
		MetadataXML: metadataXML,
	})
	if err != nil {
		t.Fatalf("CreateServiceProvider: %v", err)
	}
	if provider.EntityID != "https://sp.example.test/entity" ||
		provider.ACSURL != "https://sp.example.test/acs" ||
		provider.SLOURL != "https://sp.example.test/slo" ||
		provider.NameIDFormat != NameIDPersistent ||
		provider.MetadataXML == "" || len(provider.SigningCertificates) == 0 {
		t.Fatalf("provider = %+v", provider)
	}
	if _, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name: "Duplicate", EntityID: provider.EntityID, ACSURL: provider.ACSURL,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate SP error = %v, want ErrConflict", err)
	}
	if _, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name: "Unsafe", EntityID: "https://sp.example.test/unsafe", ACSURL: "http://sp.example.test/acs",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("insecure ACS error = %v, want ErrValidation", err)
	}
	service.AllowInsecureSPURLs = true
	if _, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name: "Local", EntityID: "https://sp.example.test/local", ACSURL: "http://localhost:9999/acs",
	}); err != nil {
		t.Fatalf("development loopback ACS: %v", err)
	}
	if _, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name: "Mismatch", EntityID: "https://sp.example.test/entity", ACSURL: "https://other.example.test/acs", MetadataXML: metadataXML,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("metadata mismatch error = %v, want ErrValidation", err)
	}
	if _, err := service.CreateServiceProvider(ctx, appID, ServiceProviderInput{
		Name: "DTD", MetadataXML: `<!DOCTYPE foo><EntityDescriptor/>`,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("DTD metadata error = %v, want ErrValidation", err)
	}

	disabled := false
	updated, err := service.UpdateServiceProvider(ctx, appID, provider.ID, ServiceProviderInput{
		Name: "Renamed", EntityID: provider.EntityID, ACSURL: provider.ACSURL, SLOURL: provider.SLOURL, Enabled: &disabled,
	})
	if err != nil {
		t.Fatalf("UpdateServiceProvider: %v", err)
	}
	if updated.Name != "Renamed" || updated.Enabled {
		t.Fatalf("updated provider = %+v", updated)
	}
	if updated.MetadataXML == "" {
		t.Fatal("update without metadata dropped existing metadata")
	}
	if err := service.DeleteServiceProvider(ctx, appID, provider.ID); err != nil {
		t.Fatalf("DeleteServiceProvider: %v", err)
	}
	if _, err := service.GetServiceProvider(ctx, appID, provider.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted provider error = %v, want ErrNotFound", err)
	}
}
