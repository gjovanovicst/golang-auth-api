package samlidp

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/crewjam/saml"
)

type spMetadata struct {
	EntityID            string
	ACSURL              string
	SLOURL              string
	SigningCertificates []string
}

func parseSPMetadata(raw string) (*spMetadata, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: SP metadata is empty", ErrValidation)
	}
	if len(raw) > maxServiceProviderMetadata {
		return nil, fmt.Errorf("%w: SP metadata exceeds the 1 MiB limit", ErrValidation)
	}
	upper := strings.ToUpper(raw)
	if strings.Contains(upper, "<!DOCTYPE") || strings.Contains(upper, "<!ENTITY") {
		return nil, fmt.Errorf("%w: SP metadata must not contain a DTD or entity declarations", ErrValidation)
	}
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal([]byte(raw), &descriptor); err != nil {
		return nil, fmt.Errorf("%w: invalid SP metadata XML", ErrValidation)
	}
	entityID := strings.TrimSpace(descriptor.EntityID)
	if entityID == "" {
		return nil, fmt.Errorf("%w: SP metadata has no entityID", ErrValidation)
	}
	if len(descriptor.SPSSODescriptors) == 0 {
		return nil, fmt.Errorf("%w: SP metadata has no SPSSODescriptor", ErrValidation)
	}
	sp := descriptor.SPSSODescriptors[0]
	if len(sp.AssertionConsumerServices) == 0 {
		return nil, fmt.Errorf("%w: SP metadata has no AssertionConsumerService", ErrValidation)
	}
	result := &spMetadata{
		EntityID: entityID,
		ACSURL:   strings.TrimSpace(sp.AssertionConsumerServices[0].Location),
	}
	if result.ACSURL == "" {
		return nil, fmt.Errorf("%w: SP metadata has an empty ACS URL", ErrValidation)
	}
	if len(sp.SingleLogoutServices) > 0 {
		result.SLOURL = strings.TrimSpace(sp.SingleLogoutServices[0].Location)
	}
	for _, keyDescriptor := range sp.KeyDescriptors {
		if keyDescriptor.Use != "" && keyDescriptor.Use != "signing" {
			continue
		}
		for _, certificate := range keyDescriptor.KeyInfo.X509Data.X509Certificates {
			value := strings.TrimSpace(certificate.Data)
			if value == "" {
				continue
			}
			decoded, decodeErr := base64.StdEncoding.DecodeString(value)
			if decodeErr != nil {
				return nil, fmt.Errorf("%w: SP metadata contains an invalid signing certificate", ErrValidation)
			}
			if _, certErr := x509.ParseCertificate(decoded); certErr != nil {
				return nil, fmt.Errorf("%w: SP metadata contains an invalid signing certificate", ErrValidation)
			}
			result.SigningCertificates = append(result.SigningCertificates, value)
		}
	}
	return result, nil
}
