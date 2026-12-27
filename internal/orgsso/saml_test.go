package orgsso

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
)

func testSAMLCertificate(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Test IdP"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

func testSAMLMetadataXML(entityID, ssoURL string, cert string) string {
	return fmt.Sprintf(`<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#" entityID="%s">
  <md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
    <md:KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>%s</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>
    <md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="%s"/>
    <md:SingleLogoutService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="%s/slo"/>
  </md:IDPSSODescriptor>
</md:EntityDescriptor>`, entityID, cert, ssoURL, strings.TrimRight(ssoURL, "/"))
}

func TestCreateSAMLProviderAndSPMetadata(t *testing.T) {
	orgID := uuid.New()
	store := verifiedDomainStore(orgID)
	service := NewService(store, testCipher(t))
	service.PublicURL = "https://api.example.test"
	idpEntity := "https://idp.example.test/entity"
	idpSSO := "https://idp.example.test/sso"
	metadata := testSAMLMetadataXML(idpEntity, idpSSO, testSAMLCertificate(t))
	provider, err := service.CreateSAMLProvider(orgID, SAMLProviderInput{
		Name: "Corp SAML", Enabled: true, JITEnabled: true,
		AllowedEmailDomains: []string{"example.com"},
		MetadataXML:         metadata,
	})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Kind != KindSAML || provider.SAMLIdPEntityID != idpEntity || provider.SAMLSsoURL != idpSSO {
		t.Fatalf("unexpected SAML provider: %+v", provider)
	}
	if ProviderSAMLCertificateCount(provider) != 1 {
		t.Fatalf("certificate count=%d, want 1", ProviderSAMLCertificateCount(provider))
	}
	result, err := service.TestSAMLProvider(orgID, provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.EntityID != idpEntity || result.SigningCertificates != 1 {
		t.Fatalf("unexpected SAML test result: %+v", result)
	}
	metadataXML, err := service.ProviderMetadataXML(provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	var descriptor saml.EntityDescriptor
	if err := xml.Unmarshal([]byte(metadataXML), &descriptor); err != nil {
		t.Fatal(err)
	}
	if descriptor.EntityID != service.SAMLMetadataURL(provider.ID) {
		t.Fatalf("SP entityID=%q, want %q", descriptor.EntityID, service.SAMLMetadataURL(provider.ID))
	}
	if !strings.Contains(metadataXML, service.SAMLACSURL(provider.ID)) {
		t.Fatalf("SP metadata missing ACS URL %q", service.SAMLACSURL(provider.ID))
	}
	if len(descriptor.SPSSODescriptors) != 1 || descriptor.SPSSODescriptors[0].NameIDFormats[0] != "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress" {
		t.Fatalf("unexpected SP descriptor: %+v", descriptor.SPSSODescriptors)
	}
}

func TestSAMLMetadataRejectsBadInput(t *testing.T) {
	orgID := uuid.New()
	store := verifiedDomainStore(orgID)
	service := NewService(store, testCipher(t))
	cert := testSAMLCertificate(t)
	cases := []string{
		"<not-xml>",
		"<!DOCTYPE foo><EntityDescriptor entityID=\"x\"/>",
		testSAMLMetadataXML("https://idp.example.test", "https://idp.example.test/sso", ""),
	}
	for _, metadata := range cases {
		if _, err := service.CreateSAMLProvider(orgID, SAMLProviderInput{
			Name: "Bad", MetadataXML: metadata,
		}); err == nil {
			t.Fatalf("invalid SAML metadata accepted: %q", metadata[:min(len(metadata), 80)])
		}
	}
	if _, err := service.CreateSAMLProvider(orgID, SAMLProviderInput{
		Name: "Bad Domain", MetadataXML: testSAMLMetadataXML("https://idp.example.test", "https://idp.example.test/sso", cert),
		AllowedEmailDomains: []string{"other.example"},
	}); err == nil {
		t.Fatal("unverified SAML allowed domain accepted")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
