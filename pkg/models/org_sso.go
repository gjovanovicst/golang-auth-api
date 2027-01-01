package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// OrganizationDomain is a DNS-verified email domain owned by an organisation. Domains are
// globally unique so two organisations can never claim the same domain for JIT or SSO
// enforcement.
type OrganizationDomain struct {
	ID                uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID    uuid.UUID  `gorm:"type:uuid;not null;index" json:"organization_id"`
	Domain            string     `gorm:"not null;uniqueIndex" json:"domain"`
	VerificationToken string     `gorm:"not null" json:"verification_token"`
	VerifiedAt        *time.Time `json:"verified_at,omitempty"`
	CreatedAt         time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides the default table name.
func (OrganizationDomain) TableName() string { return "organization_domains" }

// OrganizationSSOProvider is an upstream OIDC or SAML identity provider configuration for
// one organisation. Only the fields for Kind are populated. Secret material is encrypted at
// rest and is never included in JSON responses.
type OrganizationSSOProvider struct {
	ID                     uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID         uuid.UUID      `gorm:"type:uuid;not null;index;uniqueIndex:idx_org_sso_provider_org_name" json:"organization_id"`
	Kind                   string         `gorm:"type:varchar(10);not null" json:"kind"`
	Name                   string         `gorm:"not null;uniqueIndex:idx_org_sso_provider_org_name" json:"name"`
	Enabled                bool           `gorm:"not null;default:false" json:"enabled"`
	JITEnabled             bool           `gorm:"not null;default:false" json:"jit_enabled"`
	DefaultTeamID          *uuid.UUID     `gorm:"type:uuid" json:"default_team_id,omitempty"`
	AllowedEmailDomains    datatypes.JSON `gorm:"type:jsonb" json:"allowed_email_domains"`
	OIDCIssuer             string         `gorm:"column:oidc_issuer;type:text" json:"oidc_issuer,omitempty"`
	OIDCDiscoveryURL       string         `gorm:"column:oidc_discovery_url;type:text" json:"oidc_discovery_url,omitempty"`
	OIDCClientID           string         `gorm:"column:oidc_client_id;type:text" json:"oidc_client_id,omitempty"`
	OIDCClientSecretEnc    []byte         `gorm:"column:oidc_client_secret_enc;type:bytea" json:"-"`
	OIDCClientSecretKeyVer int16          `gorm:"column:oidc_client_secret_key_version" json:"-"`
	OIDCScopes             datatypes.JSON `gorm:"column:oidc_scopes;type:jsonb" json:"oidc_scopes"`
	OIDCEmailClaim         string         `gorm:"column:oidc_email_claim;type:varchar(100)" json:"oidc_email_claim,omitempty"`
	OIDCGroupsClaim        string         `gorm:"column:oidc_groups_claim;type:varchar(100)" json:"oidc_groups_claim,omitempty"`
	SAMLIdPEntityID        string         `gorm:"column:saml_idp_entity_id;type:text" json:"saml_idp_entity_id,omitempty"`
	SAMLSsoURL             string         `gorm:"column:saml_sso_url;type:text" json:"saml_sso_url,omitempty"`
	SAMLSloURL             string         `gorm:"column:saml_slo_url;type:text" json:"saml_slo_url,omitempty"`
	SAMLSigningCerts       datatypes.JSON `gorm:"column:saml_signing_certs;type:jsonb" json:"-"`
	SAMLMetadataXML        string         `gorm:"column:saml_metadata_xml;type:text" json:"-"`
	SAMLNameIDFormat       string         `gorm:"column:saml_name_id_format;type:varchar(255)" json:"saml_name_id_format,omitempty"`
	CreatedAt              time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt              time.Time      `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides the default table name.
func (OrganizationSSOProvider) TableName() string { return "organization_sso_providers" }

// UserExternalIdentity links an organisation user to an upstream IdP subject. Linkage is
// by immutable subject, not by email, and both the provider and the user must belong to the
// same organisation.
type UserExternalIdentity struct {
	ID          uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	ProviderID  uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_external_provider_subject" json:"provider_id"`
	UserID      uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_external_provider_user" json:"user_id"`
	Subject     string     `gorm:"not null;uniqueIndex:idx_external_provider_subject" json:"subject"`
	Email       string     `gorm:"type:varchar(320)" json:"email,omitempty"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

// TableName overrides the default table name.
func (UserExternalIdentity) TableName() string { return "user_external_identities" }

// OrganizationSSOPolicy records an organisation-wide or application-specific SSO
// enforcement mode. AppID nil is the organisation default; policies are inactive while the
// organisation has no enabled provider/verified domain.
type OrganizationSSOPolicy struct {
	ID             uuid.UUID  `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	OrganizationID uuid.UUID  `gorm:"type:uuid;not null;index" json:"organization_id"`
	AppID          *uuid.UUID `gorm:"type:uuid;index" json:"app_id,omitempty"`
	Mode           string     `gorm:"type:varchar(20);not null" json:"mode"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides the default table name.
func (OrganizationSSOPolicy) TableName() string { return "organization_sso_policies" }

// OrganizationSSOBranding stores optional, non-authoritative branding for an
// organisation's SSO login surface. Empty fields fall back to the organisation name and
// deployment theme. Exactly one row may exist per organisation.
type OrganizationSSOBranding struct {
	OrganizationID uuid.UUID `gorm:"type:uuid;primaryKey" json:"organization_id"`
	DisplayName    string    `gorm:"type:varchar(100);not null;default:''" json:"display_name"`
	LogoURL        string    `gorm:"type:text;not null;default:''" json:"logo_url"`
	PrimaryColor   string    `gorm:"type:varchar(9);not null;default:''" json:"primary_color"`
	SecondaryColor string    `gorm:"type:varchar(9);not null;default:''" json:"secondary_color"`
	CreatedAt      time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides the default table name.
func (OrganizationSSOBranding) TableName() string { return "organization_sso_branding" }
