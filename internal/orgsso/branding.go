package orgsso

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxBrandingDisplayName = 100
	maxBrandingLogoURL     = 2048
)

var brandingColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?$`)

// Branding is the resolved, safe branding for an SSO login surface. Empty optional
// fields mean the deployment theme defaults apply.
type Branding struct {
	DisplayName    string
	LogoURL        string
	PrimaryColor   string
	SecondaryColor string
}

// BrandingInput is the admin-supplied branding configuration. Empty optional fields reset
// to the organisation-name/deployment-theme fallback.
type BrandingInput struct {
	DisplayName    string
	LogoURL        string
	PrimaryColor   string
	SecondaryColor string
}

// GetBranding returns the stored branding row, or nil when the organisation uses defaults.
func (s *Service) GetBranding(organizationID uuid.UUID) (*models.OrganizationSSOBranding, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("SSO configuration is not available")
	}
	return s.Store.GetBranding(organizationID)
}

// ResolveBranding returns the effective branding with the organisation-name fallback.
func (s *Service) ResolveBranding(organizationID uuid.UUID) (Branding, error) {
	if s == nil || s.Store == nil {
		return Branding{}, errors.New("SSO configuration is not available")
	}
	stored, err := s.Store.GetBranding(organizationID)
	if err != nil {
		return Branding{}, err
	}
	branding := Branding{}
	if stored != nil {
		branding.DisplayName = stored.DisplayName
		branding.LogoURL = stored.LogoURL
		branding.PrimaryColor = stored.PrimaryColor
		branding.SecondaryColor = stored.SecondaryColor
	}
	if branding.DisplayName == "" {
		name, nameErr := s.Store.OrganizationName(organizationID)
		if nameErr == nil {
			branding.DisplayName = name
		} else if !errors.Is(nameErr, gorm.ErrRecordNotFound) {
			return Branding{}, nameErr
		}
	}
	return branding, nil
}

// BrandingForApp resolves the branding of the organisation owning an application.
func (s *Service) BrandingForApp(appID uuid.UUID) (Branding, error) {
	if s == nil || s.Store == nil {
		return Branding{}, errors.New("SSO configuration is not available")
	}
	organizationID, err := s.Store.OrganizationIDForApp(appID)
	if err != nil {
		return Branding{}, err
	}
	return s.ResolveBranding(organizationID)
}

// SetBranding validates and upserts the organisation's branding. An all-empty input removes
// the stored row and returns the fallback-only state.
func (s *Service) SetBranding(organizationID uuid.UUID, input BrandingInput) (*models.OrganizationSSOBranding, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("SSO configuration is not available")
	}
	displayName, err := validateBrandingDisplayName(input.DisplayName)
	if err != nil {
		return nil, err
	}
	logoURL, err := validateBrandingLogoURL(input.LogoURL)
	if err != nil {
		return nil, err
	}
	primaryColor, err := validateBrandingColor(input.PrimaryColor, "primary_color")
	if err != nil {
		return nil, err
	}
	secondaryColor, err := validateBrandingColor(input.SecondaryColor, "secondary_color")
	if err != nil {
		return nil, err
	}
	if displayName == "" && logoURL == "" && primaryColor == "" && secondaryColor == "" {
		if err := s.Store.DeleteBranding(organizationID); err != nil {
			return nil, err
		}
		return nil, nil
	}
	branding := &models.OrganizationSSOBranding{
		OrganizationID: organizationID,
		DisplayName:    displayName,
		LogoURL:        logoURL,
		PrimaryColor:   primaryColor,
		SecondaryColor: secondaryColor,
	}
	if err := s.Store.UpsertBranding(branding); err != nil {
		return nil, err
	}
	return branding, nil
}

// DeleteBranding removes the branded row; the organisation name and deployment theme
// become the effective fallback immediately.
func (s *Service) DeleteBranding(organizationID uuid.UUID) error {
	if s == nil || s.Store == nil {
		return errors.New("SSO configuration is not available")
	}
	return s.Store.DeleteBranding(organizationID)
}

func validateBrandingDisplayName(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if len([]rune(value)) > maxBrandingDisplayName {
		return "", invalidf("display_name must be at most %d characters", maxBrandingDisplayName)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", invalidf("display_name must not contain control characters")
		}
		if r == '<' || r == '>' {
			return "", invalidf("display_name must be plain text")
		}
	}
	return value, nil
}

func validateBrandingLogoURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if len(value) > maxBrandingLogoURL {
		return "", invalidf("logo_url must be at most %d characters", maxBrandingLogoURL)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", invalidf("logo_url must not contain control characters")
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" ||
		parsed.Hostname() == "" || parsed.User != nil {
		return "", invalidf("logo_url must be a public https URL")
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".home.arpa") {
		return "", invalidf("logo_url must be a public https URL")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicBrandingIP(ip) {
		return "", invalidf("logo_url must be a public https URL")
	}
	return value, nil
}

func isPublicBrandingIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	// Carrier-grade NAT (100.64.0.0/10) is not a public internet destination.
	if ipv4 := ip.To4(); ipv4 != nil && ipv4[0] == 100 && ipv4[1] >= 64 && ipv4[1] <= 127 {
		return false
	}
	return true
}

func validateBrandingColor(raw, field string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if !brandingColorPattern.MatchString(value) {
		return "", invalidf("%s must be a hex colour token (#RGB or #RRGGBB)", field)
	}
	return value, nil
}
