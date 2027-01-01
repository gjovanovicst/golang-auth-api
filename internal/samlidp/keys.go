package samlidp

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
)

const signingKeyBits = 2048

type keyMaterial struct {
	PrivateKey *rsa.PrivateKey
	Cert       *x509.Certificate
	PrivatePEM string
	CertPEM    string
	KeyID      string
}

func (s *Service) generateKeyMaterial() (*keyMaterial, error) {
	if s.Cipher == nil || !s.Cipher.Enabled() {
		return nil, ErrEncryptionUnavailable
	}
	key, err := rsa.GenerateKey(rand.Reader, signingKeyBits)
	if err != nil {
		return nil, fmt.Errorf("saml idp: generate signing key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("saml idp: generate certificate serial: %w", err)
	}
	now := s.now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Auth API SAML IdP", Organization: []string{"Auth API"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(2, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("saml idp: create signing certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("saml idp: parse signing certificate: %w", err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("saml idp: marshal signing key: %w", err)
	}
	privatePEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}))
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	fingerprint := sha256.Sum256(cert.Raw)
	return &keyMaterial{
		PrivateKey: key,
		Cert:       cert,
		PrivatePEM: privatePEM,
		CertPEM:    certPEM,
		KeyID:      base64.RawURLEncoding.EncodeToString(fingerprint[:16]),
	}, nil
}

func (s *Service) applyKeyMaterial(config *models.SAMLIdPConfig, material *keyMaterial) error {
	if s.Cipher == nil || !s.Cipher.Enabled() {
		return ErrEncryptionUnavailable
	}
	encrypted, version, err := s.Cipher.Encrypt(material.PrivatePEM)
	if err != nil {
		return fmt.Errorf("saml idp: encrypt signing key: %w", err)
	}
	config.SigningKeyEnc = encrypted
	config.SigningKeyKeyVersion = version
	config.CurrentKeyID = material.KeyID
	config.CurrentCertificatePEM = material.CertPEM
	return nil
}

func parsePrivateKeyPEM(value string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("saml idp: signing key PEM is invalid")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("saml idp: parse signing key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("saml idp: signing key is not RSA")
	}
	return key, nil
}

func parseCertificatePEM(value string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("saml idp: certificate PEM is invalid")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("saml idp: parse certificate: %w", err)
	}
	return cert, nil
}
