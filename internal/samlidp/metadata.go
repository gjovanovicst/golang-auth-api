package samlidp

import (
	"context"
	"crypto/x509"
	"encoding/xml"
	"fmt"
	"net/url"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
)

// Metadata returns the public SAML IdP metadata XML for an application. The document
// exposes only public signing certificates; private key material is never serialized.
func (s *Service) Metadata(ctx context.Context, applicationID uuid.UUID) ([]byte, error) {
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
		return nil, fmt.Errorf("saml idp: decrypt signing key: %w", err)
	}
	privateKey, err := parsePrivateKeyPEM(privatePEM)
	if err != nil {
		return nil, err
	}
	certificate, err := parseCertificatePEM(config.CurrentCertificatePEM)
	if err != nil {
		return nil, err
	}

	metadataURL, _ := url.Parse(s.metadataURL(applicationID))
	ssoURL, _ := url.Parse(s.ssoURL(applicationID))
	sloURL, _ := url.Parse(s.sloURL(applicationID))
	if metadataURL == nil || ssoURL == nil || sloURL == nil {
		return nil, fmt.Errorf("%w: public URL is not configured", ErrValidation)
	}

	identityProvider := &saml.IdentityProvider{
		Key:         privateKey,
		Certificate: certificate,
		MetadataURL: *metadataURL,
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
	if config.PreviousCertificatePEM != "" &&
		config.PreviousKeyRetireAt != nil &&
		s.now().Before(*config.PreviousKeyRetireAt) {
		previous, parseErr := parseCertificatePEM(config.PreviousCertificatePEM)
		if parseErr != nil {
			return nil, parseErr
		}
		identityProvider.ExtraCertificates = []*x509.Certificate{previous}
	}

	descriptor := identityProvider.Metadata()
	descriptor.EntityID = s.EffectiveEntityID(config, applicationID)
	encoded, err := xml.MarshalIndent(descriptor, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("saml idp: encode metadata: %w", err)
	}
	return append([]byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"), encoded...), nil
}
