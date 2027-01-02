package orgsso

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

const (
	defaultSAMLNameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
	maxSAMLMetadataBytes    = 512 << 10
)

// SAMLProviderInput is the admin-supplied SAML SP configuration. MetadataXML is the IdP
// metadata document; entity/endpoint/cert fields are derived from it and verified before
// storage.
type SAMLProviderInput struct {
	Name                string
	Enabled             bool
	JITEnabled          bool
	DefaultTeamID       *uuid.UUID
	AllowedEmailDomains []string
	MetadataXML         string
	NameIDFormat        string
}

// SAMLTestResult is the safe result of SAML metadata/certificate validation.
type SAMLTestResult struct {
	EntityID            string `json:"entity_id"`
	SingleSignOnURL     string `json:"sso_url"`
	SingleLogoutURL     string `json:"slo_url,omitempty"`
	SigningCertificates int    `json:"signing_certificates"`
}

// SAMLMetadataURL is the provider-specific SP metadata URL used as the SP entity id.
func (s *Service) SAMLMetadataURL(providerID uuid.UUID) string {
	base := strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	return base + "/auth/sso/saml/metadata/" + providerID.String()
}

// SAMLACSURL is the provider-specific Assertion Consumer Service URL.
func (s *Service) SAMLACSURL(providerID uuid.UUID) string {
	base := strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	return base + "/auth/sso/saml/" + providerID.String() + "/acs"
}

func (s *Service) parseSAMLMetadata(raw string) (*saml.EntityDescriptor, []string, error) {
	if len(raw) > maxSAMLMetadataBytes {
		return nil, nil, invalidf("SAML metadata is too large")
	}
	if strings.Contains(strings.ToUpper(raw), "<!DOCTYPE") || strings.Contains(strings.ToUpper(raw), "<!ENTITY") {
		return nil, nil, invalidf("SAML metadata must not contain DOCTYPE or entity declarations")
	}
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal([]byte(raw), &descriptor); err != nil {
		return nil, nil, invalidf("SAML metadata is not valid XML")
	}
	if strings.TrimSpace(descriptor.EntityID) == "" {
		return nil, nil, invalidf("SAML metadata is missing the IdP entityID")
	}
	if len(descriptor.IDPSSODescriptors) == 0 {
		return nil, nil, invalidf("SAML metadata has no IDPSSODescriptor")
	}
	idp := descriptor.IDPSSODescriptors[0]
	ssoURL := ""
	for _, service := range idp.SingleSignOnServices {
		if service.Binding == saml.HTTPRedirectBinding || ssoURL == "" {
			ssoURL = strings.TrimSpace(service.Location)
			if service.Binding == saml.HTTPRedirectBinding {
				break
			}
		}
	}
	if ssoURL == "" {
		return nil, nil, invalidf("SAML metadata has no SingleSignOnService")
	}
	if err := validateOutboundURL(ssoURL); err != nil {
		return nil, nil, invalidf("SAML metadata has an invalid SingleSignOnService URL")
	}
	certs := make([]string, 0)
	seen := map[string]bool{}
	for _, keyDescriptor := range idp.KeyDescriptors {
		if keyDescriptor.Use != "" && keyDescriptor.Use != "signing" {
			continue
		}
		for _, cert := range keyDescriptor.KeyInfo.X509Data.X509Certificates {
			value := strings.Join(strings.Fields(cert.Data), "")
			if value == "" || seen[value] {
				continue
			}
			der, decodeErr := base64.StdEncoding.DecodeString(value)
			if decodeErr != nil {
				return nil, nil, invalidf("SAML metadata contains an invalid signing certificate")
			}
			if _, parseErr := x509.ParseCertificate(der); parseErr != nil {
				return nil, nil, invalidf("SAML metadata contains an invalid signing certificate")
			}
			seen[value] = true
			certs = append(certs, value)
		}
	}
	if len(certs) == 0 {
		return nil, nil, invalidf("SAML metadata has no signing certificate")
	}
	return &descriptor, certs, nil
}

func (s *Service) buildSAMLProvider(organizationID uuid.UUID, existing *models.OrganizationSSOProvider, input SAMLProviderInput) (*models.OrganizationSSOProvider, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, invalidf("provider name is required")
	}
	var excludeID uuid.UUID
	if existing != nil {
		excludeID = existing.ID
	}
	if err := s.ensureUniqueProviderName(organizationID, name, excludeID); err != nil {
		return nil, err
	}
	allowedDomains, err := s.normalizedAllowedDomains(organizationID, input.AllowedEmailDomains)
	if err != nil {
		return nil, err
	}
	if input.DefaultTeamID != nil {
		belongs, teamErr := s.Store.TeamBelongsToOrganization(organizationID, *input.DefaultTeamID)
		if teamErr != nil {
			return nil, teamErr
		}
		if !belongs {
			return nil, invalidf("default_team_id does not belong to this organization")
		}
	}
	metadataXML := strings.TrimSpace(input.MetadataXML)
	if metadataXML == "" && existing != nil {
		metadataXML = existing.SAMLMetadataXML
	}
	if metadataXML == "" {
		return nil, invalidf("SAML IdP metadata XML is required")
	}
	descriptor, certs, err := s.parseSAMLMetadata(metadataXML)
	if err != nil {
		return nil, err
	}
	nameIDFormat := strings.TrimSpace(input.NameIDFormat)
	if nameIDFormat == "" {
		nameIDFormat = defaultSAMLNameIDFormat
	}
	ssoURL := ""
	sloURL := ""
	for _, service := range descriptor.IDPSSODescriptors[0].SingleSignOnServices {
		if service.Binding == saml.HTTPRedirectBinding || ssoURL == "" {
			ssoURL = service.Location
			if service.Binding == saml.HTTPRedirectBinding {
				break
			}
		}
	}
	if len(descriptor.IDPSSODescriptors[0].SingleLogoutServices) > 0 {
		sloURL = descriptor.IDPSSODescriptors[0].SingleLogoutServices[0].Location
	}
	if existing == nil {
		existing = &models.OrganizationSSOProvider{OrganizationID: organizationID, Kind: KindSAML}
	} else {
		copy := *existing
		existing = &copy
	}
	existing.Name = name
	existing.Enabled = input.Enabled
	existing.JITEnabled = input.JITEnabled
	existing.DefaultTeamID = input.DefaultTeamID
	existing.AllowedEmailDomains = encodeStrings(allowedDomains)
	existing.SAMLIdPEntityID = descriptor.EntityID
	existing.SAMLSsoURL = ssoURL
	existing.SAMLSloURL = sloURL
	existing.SAMLSigningCerts = encodeStrings(certs)
	existing.SAMLMetadataXML = metadataXML
	existing.SAMLNameIDFormat = nameIDFormat
	return existing, nil
}

// CreateSAMLProvider validates IdP metadata and stores a SAML provider.
func (s *Service) CreateSAMLProvider(organizationID uuid.UUID, input SAMLProviderInput) (*models.OrganizationSSOProvider, error) {
	provider, err := s.buildSAMLProvider(organizationID, nil, input)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CreateProvider(provider); err != nil {
		return nil, translateProviderWriteError(err)
	}
	return provider, nil
}

// UpdateSAMLProvider replaces a SAML provider's metadata/configuration.
func (s *Service) UpdateSAMLProvider(organizationID, providerID uuid.UUID, input SAMLProviderInput) (*models.OrganizationSSOProvider, error) {
	existing, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrProviderNotFound
	}
	if existing.Kind != KindSAML {
		return nil, invalidf("provider is not a SAML provider")
	}
	provider, err := s.buildSAMLProvider(organizationID, existing, input)
	if err != nil {
		return nil, err
	}
	if err := s.Store.UpdateProvider(provider); err != nil {
		return nil, translateProviderWriteError(err)
	}
	return provider, nil
}

// TestSAMLProvider re-validates stored IdP metadata and certificates.
func (s *Service) TestSAMLProvider(organizationID, providerID uuid.UUID) (*SAMLTestResult, error) {
	provider, err := s.Store.GetProvider(organizationID, providerID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderNotFound
	}
	if provider.Kind != KindSAML {
		return nil, invalidf("provider is not a SAML provider")
	}
	descriptor, certs, err := s.parseSAMLMetadata(provider.SAMLMetadataXML)
	if err != nil {
		return nil, err
	}
	return &SAMLTestResult{
		EntityID: descriptor.EntityID, SingleSignOnURL: provider.SAMLSsoURL,
		SingleLogoutURL: provider.SAMLSloURL, SigningCertificates: len(certs),
	}, nil
}

// samlServiceProvider builds the crewjam ServiceProvider for a configured SAML provider.
func (s *Service) samlServiceProvider(provider *models.OrganizationSSOProvider) (*saml.ServiceProvider, error) {
	descriptor, _, err := s.parseSAMLMetadata(provider.SAMLMetadataXML)
	if err != nil {
		return nil, err
	}
	metadataURL, err := parseSAMLAbsoluteURL(s.SAMLMetadataURL(provider.ID))
	if err != nil {
		return nil, err
	}
	acsURL, err := parseSAMLAbsoluteURL(s.SAMLACSURL(provider.ID))
	if err != nil {
		return nil, err
	}
	nameIDFormat := provider.SAMLNameIDFormat
	if strings.TrimSpace(nameIDFormat) == "" {
		nameIDFormat = defaultSAMLNameIDFormat
	}
	return &saml.ServiceProvider{
		EntityID:                 metadataURL.String(),
		MetadataURL:              *metadataURL,
		AcsURL:                   *acsURL,
		IDPMetadata:              descriptor,
		AuthnNameIDFormat:        saml.NameIDFormat(nameIDFormat),
		RejectExpiredIDPMetadata: true,
		RejectSHA1Signatures:     true,
		AllowIDPInitiated:        false,
		// The address an IdP writes into the assertion is not compared with the connection:
		// behind a proxy RemoteAddr is the proxy, and the browser may reach the IdP over
		// another IP family. The signature, InResponseTo, the browser-bound login state and
		// the replay store bind the response.
		ClientAddress: func(*http.Request) string { return "" },
	}, nil
}

// ProviderMetadataXML returns the public SP metadata document for a SAML provider. The SP
// entity id and ACS URL are provider-specific so one IdP entity can serve multiple orgs.
func (s *Service) ProviderMetadataXML(providerID uuid.UUID) (string, error) {
	provider, err := s.Store.GetProviderByID(providerID)
	if err != nil {
		return "", err
	}
	if provider == nil || provider.Kind != KindSAML {
		return "", ErrProviderNotFound
	}
	sp, err := s.samlServiceProvider(provider)
	if err != nil {
		return "", err
	}
	payload, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		return "", err
	}
	return xml.Header + string(payload), nil
}

func parseSAMLAbsoluteURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Scheme == "" {
		return nil, errors.New("invalid SAML URL")
	}
	return parsed, nil
}
