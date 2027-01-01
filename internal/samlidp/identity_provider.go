package samlidp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"github.com/russellhaering/goxmldsig"
)

// IdentityProvider builds the SAML IdP for one application with the current signing
// key and metadata/SSO/SLO URLs. The caller attaches the per-request ServiceProviderProvider,
// SessionProvider and ReplayCache.
func (s *Service) IdentityProvider(ctx context.Context, applicationID uuid.UUID) (*saml.IdentityProvider, error) {
	config, err := s.GetConfig(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	if config == nil || !config.Enabled {
		return nil, ErrNotEnabled
	}
	if len(config.SigningKeyEnc) == 0 || config.CurrentCertificatePEM == "" {
		return nil, ErrEncryptionUnavailable
	}
	if s.Cipher == nil || !s.Cipher.Enabled() {
		return nil, ErrEncryptionUnavailable
	}
	privatePEM, err := s.Cipher.Decrypt(config.SigningKeyEnc, config.SigningKeyKeyVersion)
	if err != nil {
		return nil, ErrEncryptionUnavailable
	}
	privateKey, err := parsePrivateKeyPEM(privatePEM)
	if err != nil {
		return nil, err
	}
	certificate, err := parseCertificatePEM(config.CurrentCertificatePEM)
	if err != nil {
		return nil, err
	}
	entityID, err := url.Parse(s.EffectiveEntityID(config, applicationID))
	if err != nil || entityID.Scheme == "" || entityID.Host == "" {
		return nil, ErrValidation
	}
	ssoURL, err := url.Parse(s.ssoURL(applicationID))
	if err != nil {
		return nil, ErrValidation
	}
	sloURL, err := url.Parse(s.sloURL(applicationID))
	if err != nil {
		return nil, ErrValidation
	}
	idp := &saml.IdentityProvider{
		Key:         privateKey,
		Certificate: certificate,
		MetadataURL: *entityID,
		SSOURL:      *ssoURL,
		LogoutURL:   *sloURL,
		LogoutBindings: []string{
			saml.HTTPRedirectBinding,
			saml.HTTPPostBinding,
		},
		NameIDFormats: []saml.NameIDFormat{
			saml.PersistentNameIDFormat,
			saml.EmailAddressNameIDFormat,
			saml.TransientNameIDFormat,
		},
	}
	if s.Now != nil {
		idp.Clock = dsig.NewFakeClockAt(s.now())
	}
	return idp, nil
}

// ServiceProviderMetadata builds the SP metadata document for one registered SP of an
// application. A disabled or unknown registration is reported as ErrNotFound so SSO/SLO
// fail closed and never send assertions to an unregistered ACS/SLO location.
func (s *Service) ServiceProviderMetadata(
	ctx context.Context,
	applicationID uuid.UUID,
	entityID string,
) (*saml.EntityDescriptor, error) {
	config, err := s.GetConfig(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	if config == nil || !config.Enabled {
		return nil, ErrNotEnabled
	}
	provider, err := s.GetServiceProviderByEntityID(ctx, applicationID, entityID)
	if err != nil {
		return nil, err
	}
	if !provider.Enabled {
		return nil, ErrNotFound
	}
	return serviceProviderMetadata(provider)
}

func serviceProviderMetadata(provider *models.SAMLServiceProvider) (*saml.EntityDescriptor, error) {
	var signingCerts []string
	if len(provider.SigningCertificates) > 0 {
		if err := json.Unmarshal(provider.SigningCertificates, &signingCerts); err != nil {
			return nil, ErrValidation
		}
	}
	keyDescriptors := make([]saml.KeyDescriptor, 0, len(signingCerts))
	for _, cert := range signingCerts {
		if strings.TrimSpace(cert) == "" {
			continue
		}
		keyDescriptors = append(keyDescriptors, saml.KeyDescriptor{
			Use: "signing",
			KeyInfo: saml.KeyInfo{
				X509Data: saml.X509Data{
					X509Certificates: []saml.X509Certificate{{Data: cert}},
				},
			},
		})
	}
	assertionConsumerServices := []saml.IndexedEndpoint{{
		Binding:   saml.HTTPPostBinding,
		Location:  provider.ACSURL,
		Index:     0,
		IsDefault: boolPointer(true),
	}}
	singleLogoutServices := make([]saml.Endpoint, 0, 2)
	if strings.TrimSpace(provider.SLOURL) != "" {
		singleLogoutServices = append(singleLogoutServices,
			saml.Endpoint{Binding: saml.HTTPRedirectBinding, Location: provider.SLOURL},
			saml.Endpoint{Binding: saml.HTTPPostBinding, Location: provider.SLOURL},
		)
	}
	spDescriptor := saml.SPSSODescriptor{
		SSODescriptor: saml.SSODescriptor{
			RoleDescriptor: saml.RoleDescriptor{
				ProtocolSupportEnumeration: "urn:oasis:names:tc:SAML:2.0:protocol",
				KeyDescriptors:             keyDescriptors,
			},
			SingleLogoutServices: singleLogoutServices,
			NameIDFormats: []saml.NameIDFormat{
				saml.PersistentNameIDFormat,
				saml.EmailAddressNameIDFormat,
				saml.TransientNameIDFormat,
			},
		},
		AssertionConsumerServices: assertionConsumerServices,
	}
	return &saml.EntityDescriptor{
		EntityID:         provider.EntityID,
		SPSSODescriptors: []saml.SPSSODescriptor{spDescriptor},
	}, nil
}

func boolPointer(value bool) *bool {
	return &value
}

// serviceProviderProvider adapts the registered SP store to crewjam's
// saml.ServiceProviderProvider.
type serviceProviderProvider struct {
	service       *Service
	applicationID uuid.UUID
}

func (p serviceProviderProvider) GetServiceProvider(r *http.Request, entityID string) (*saml.EntityDescriptor, error) {
	if p.service == nil {
		return nil, os.ErrNotExist
	}
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	metadata, err := p.service.ServiceProviderMetadata(ctx, p.applicationID, entityID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotEnabled) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return metadata, nil
}
