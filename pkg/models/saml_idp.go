package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// SAMLIdPConfig is the per-application SAML 2.0 identity-provider configuration. The
// private signing key is encrypted at rest and is never serialized. The previous
// certificate is retained only for the bounded metadata overlap after a key rotation.
type SAMLIdPConfig struct {
	ApplicationID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"application_id"`
	Enabled                bool       `gorm:"not null;default:false" json:"enabled"`
	EntityID               string     `gorm:"column:entity_id;type:varchar(500);not null;default:''" json:"entity_id,omitempty"`
	CurrentKeyID           string     `gorm:"column:current_key_id;type:varchar(100);not null;default:''" json:"current_key_id,omitempty"`
	SigningKeyEnc          []byte     `gorm:"column:signing_key_enc;type:bytea" json:"-"`
	SigningKeyKeyVersion   int16      `gorm:"column:signing_key_key_version;default:0" json:"-"`
	CurrentCertificatePEM  string     `gorm:"column:current_certificate_pem;type:text" json:"-"`
	PreviousKeyID          string     `gorm:"column:previous_key_id;type:varchar(100);not null;default:''" json:"previous_key_id,omitempty"`
	PreviousCertificatePEM string     `gorm:"column:previous_certificate_pem;type:text" json:"-"`
	PreviousKeyRetireAt    *time.Time `gorm:"column:previous_key_retire_at" json:"previous_key_retire_at,omitempty"`
	CreatedAt              time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt              time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides GORM's default table name.
func (SAMLIdPConfig) TableName() string { return "saml_idp_configs" }

// SAMLServiceProvider is one registered SAML 2.0 service provider for an application.
// Certificates from the imported metadata are stored as JSON for later AuthnRequest
// signature validation; the raw metadata is retained for auditability.
type SAMLServiceProvider struct {
	ID                  uuid.UUID      `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	ApplicationID       uuid.UUID      `gorm:"type:uuid;not null;index;uniqueIndex:idx_saml_sp_app_entity" json:"application_id"`
	Name                string         `gorm:"not null" json:"name"`
	EntityID            string         `gorm:"type:text;not null;uniqueIndex:idx_saml_sp_app_entity" json:"entity_id"`
	ACSURL              string         `gorm:"column:acs_url;type:text;not null" json:"acs_url"`
	SLOURL              string         `gorm:"column:slo_url;type:text;not null;default:''" json:"slo_url,omitempty"`
	NameIDFormat        string         `gorm:"type:varchar(50);not null;default:'persistent'" json:"name_id_format"`
	AttributeMapping    datatypes.JSON `gorm:"type:jsonb" json:"-"`
	Enabled             bool           `gorm:"not null;default:true" json:"enabled"`
	MetadataXML         string         `gorm:"column:metadata_xml;type:text;not null;default:''" json:"-"`
	SigningCertificates datatypes.JSON `gorm:"type:jsonb" json:"-"`
	CreatedAt           time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time      `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName overrides GORM's default table name.
func (SAMLServiceProvider) TableName() string { return "saml_service_providers" }
