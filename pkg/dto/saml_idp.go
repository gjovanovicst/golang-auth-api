package dto

import "time"

// SAMLIdPConfigResponse is the admin view of an application's SAML IdP configuration.
// Private key material is never included; the public certificate and public URLs are.
type SAMLIdPConfigResponse struct {
	ApplicationID          string     `json:"application_id"`
	Configured             bool       `json:"configured"`
	Enabled                bool       `json:"enabled"`
	EntityID               string     `json:"entity_id"`
	EntityIDOverride       string     `json:"entity_id_override,omitempty"`
	MetadataURL            string     `json:"metadata_url"`
	SSOURL                 string     `json:"sso_url"`
	SLOURL                 string     `json:"slo_url"`
	CurrentKeyID           string     `json:"current_key_id,omitempty"`
	CertificatePEM         string     `json:"certificate_pem,omitempty"`
	PreviousKeyID          string     `json:"previous_key_id,omitempty"`
	PreviousCertificatePEM string     `json:"previous_certificate_pem,omitempty"`
	PreviousKeyRetireAt    *time.Time `json:"previous_key_retire_at,omitempty"`
}

// UpdateSAMLIdPConfigRequest updates the enabled state and optional entity-ID override.
// Leaving entity_id empty uses the public metadata URL as the entity ID.
type UpdateSAMLIdPConfigRequest struct {
	Enabled  bool   `json:"enabled"`
	EntityID string `json:"entity_id,omitempty"`
}

// SAMLServiceProviderResponse is the admin view of one registered SP.
type SAMLServiceProviderResponse struct {
	ID               string            `json:"id"`
	ApplicationID    string            `json:"application_id"`
	Name             string            `json:"name"`
	EntityID         string            `json:"entity_id"`
	ACSURL           string            `json:"acs_url"`
	SLOURL           string            `json:"slo_url,omitempty"`
	NameIDFormat     string            `json:"name_id_format"`
	AttributeMapping map[string]string `json:"attribute_mapping"`
	Enabled          bool              `json:"enabled"`
	HasMetadata      bool              `json:"has_metadata"`
	MetadataXML      string            `json:"metadata_xml,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// SAMLSSOCompleteRequest carries the browser-bound SAML login transaction state to the
// authenticated completion endpoint.
type SAMLSSOCompleteRequest struct {
	State string `json:"state" form:"state" binding:"required"`
}

// SAMLServiceProviderListResponse lists an application's registered SPs.
type SAMLServiceProviderListResponse struct {
	ServiceProviders []SAMLServiceProviderResponse `json:"service_providers"`
}

// SAMLServiceProviderRequest creates or updates one SP registration. MetadataXML may be
// supplied instead of explicit entity/ACS details; if both are supplied they must agree.
type SAMLServiceProviderRequest struct {
	Name             string            `json:"name"`
	EntityID         string            `json:"entity_id,omitempty"`
	ACSURL           string            `json:"acs_url,omitempty"`
	SLOURL           string            `json:"slo_url,omitempty"`
	NameIDFormat     string            `json:"name_id_format,omitempty"`
	AttributeMapping map[string]string `json:"attribute_mapping,omitempty"`
	Enabled          *bool             `json:"enabled,omitempty"`
	MetadataXML      string            `json:"metadata_xml,omitempty"`
}
