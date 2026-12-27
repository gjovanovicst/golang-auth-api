package dto

import "time"

// CreateOrganizationDomainRequest claims one email domain for an organisation.
type CreateOrganizationDomainRequest struct {
	Domain string `json:"domain" binding:"required" example:"example.com"`
}

// OrganizationDomainResponse describes an organisation domain and its DNS challenge.
type OrganizationDomainResponse struct {
	ID                 string     `json:"id"`
	OrganizationID     string     `json:"organization_id"`
	Domain             string     `json:"domain"`
	Verified           bool       `json:"verified"`
	VerifiedAt         *time.Time `json:"verified_at,omitempty"`
	VerificationRecord string     `json:"verification_record"`
	VerificationValue  string     `json:"verification_value"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// SetOrganizationSSOPolicyRequest upserts the org default (empty app_id) or an
// application-specific policy override.
type SetOrganizationSSOPolicyRequest struct {
	AppID string `json:"app_id,omitempty"`
	Mode  string `json:"mode" binding:"required" example:"required"`
}

// OrganizationSSOPolicyResponse is the safe representation of an SSO enforcement policy.
type OrganizationSSOPolicyResponse struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	AppID          string    `json:"app_id,omitempty"`
	Mode           string    `json:"mode"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CreateOIDCProviderRequest configures an upstream OIDC identity provider. The client
// secret is write-only and is never returned by the API.
type CreateOIDCProviderRequest struct {
	Name                string   `json:"name" binding:"required" example:"Corp Entra ID"`
	Enabled             bool     `json:"enabled"`
	JITEnabled          bool     `json:"jit_enabled"`
	DefaultTeamID       string   `json:"default_team_id,omitempty"`
	AllowedEmailDomains []string `json:"allowed_email_domains,omitempty"`
	Issuer              string   `json:"issuer" binding:"required" example:"https://login.microsoftonline.com/<tenant>/v2.0"`
	DiscoveryURL        string   `json:"discovery_url,omitempty"`
	ClientID            string   `json:"client_id" binding:"required"`
	ClientSecret        string   `json:"client_secret,omitempty"`
	Scopes              []string `json:"scopes,omitempty"`
	EmailClaim          string   `json:"email_claim,omitempty"`
	GroupsClaim         string   `json:"groups_claim,omitempty"`
}

// UpdateOIDCProviderRequest is the replacement payload for an OIDC provider. An empty
// client_secret keeps the stored ciphertext.
type UpdateOIDCProviderRequest struct {
	Name                string   `json:"name" binding:"required" example:"Corp Entra ID"`
	Enabled             bool     `json:"enabled"`
	JITEnabled          bool     `json:"jit_enabled"`
	DefaultTeamID       string   `json:"default_team_id,omitempty"`
	AllowedEmailDomains []string `json:"allowed_email_domains,omitempty"`
	Issuer              string   `json:"issuer" binding:"required"`
	DiscoveryURL        string   `json:"discovery_url,omitempty"`
	ClientID            string   `json:"client_id" binding:"required"`
	ClientSecret        string   `json:"client_secret,omitempty"`
	Scopes              []string `json:"scopes,omitempty"`
	EmailClaim          string   `json:"email_claim,omitempty"`
	GroupsClaim         string   `json:"groups_claim,omitempty"`
}

// CreateSAMLProviderRequest configures a SAML 2.0 IdP using its metadata document. IdP
// entity id, SSO/SLO endpoints and signing certificates are derived from the metadata.
type CreateSAMLProviderRequest struct {
	Name                string   `json:"name" binding:"required" example:"Corp SAML IdP"`
	Enabled             bool     `json:"enabled"`
	JITEnabled          bool     `json:"jit_enabled"`
	DefaultTeamID       string   `json:"default_team_id,omitempty"`
	AllowedEmailDomains []string `json:"allowed_email_domains,omitempty"`
	MetadataXML         string   `json:"idp_metadata_xml" binding:"required"`
	NameIDFormat        string   `json:"name_id_format,omitempty" example:"urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"`
}

// UpdateSAMLProviderRequest replaces a SAML provider's configuration. If idp_metadata_xml
// is empty, the stored metadata is retained.
type UpdateSAMLProviderRequest struct {
	Name                string   `json:"name" binding:"required"`
	Enabled             bool     `json:"enabled"`
	JITEnabled          bool     `json:"jit_enabled"`
	DefaultTeamID       string   `json:"default_team_id,omitempty"`
	AllowedEmailDomains []string `json:"allowed_email_domains,omitempty"`
	MetadataXML         string   `json:"idp_metadata_xml,omitempty"`
	NameIDFormat        string   `json:"name_id_format,omitempty"`
}

// OrganizationSSOProviderResponse is the safe admin representation of a provider. Secret
// material, certificates and raw metadata are intentionally omitted.
type OrganizationSSOProviderResponse struct {
	ID                     string    `json:"id"`
	OrganizationID         string    `json:"organization_id"`
	Kind                   string    `json:"kind"`
	Name                   string    `json:"name"`
	Enabled                bool      `json:"enabled"`
	JITEnabled             bool      `json:"jit_enabled"`
	DefaultTeamID          string    `json:"default_team_id,omitempty"`
	AllowedEmailDomains    []string  `json:"allowed_email_domains"`
	OIDCIssuer             string    `json:"oidc_issuer,omitempty"`
	OIDCDiscoveryURL       string    `json:"oidc_discovery_url,omitempty"`
	OIDCClientID           string    `json:"oidc_client_id,omitempty"`
	OIDCClientSecretStored bool      `json:"oidc_client_secret_stored"`
	OIDCRedirectURI        string    `json:"oidc_redirect_uri,omitempty"`
	OIDCScopes             []string  `json:"oidc_scopes,omitempty"`
	OIDCEmailClaim         string    `json:"oidc_email_claim,omitempty"`
	OIDCGroupsClaim        string    `json:"oidc_groups_claim,omitempty"`
	SAMLIdPEntityID        string    `json:"saml_idp_entity_id,omitempty"`
	SAMLSsoURL             string    `json:"saml_sso_url,omitempty"`
	SAMLSloURL             string    `json:"saml_slo_url,omitempty"`
	SAMLNameIDFormat       string    `json:"saml_name_id_format,omitempty"`
	SAMLCertificateCount   int       `json:"saml_signing_certificates,omitempty"`
	SAMLMetadataStored     bool      `json:"saml_metadata_stored"`
	SAMLMetadataURL        string    `json:"saml_metadata_url,omitempty"`
	SAMLACSURL             string    `json:"saml_acs_url,omitempty"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

// PublicSSOProviderResponse is the minimal provider information exposed to an app login
// page. It intentionally contains no issuer, client id, secret, certificate or domain.
type PublicSSOProviderResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// OIDCProviderTestResponse is returned by the provider connection test.
type OIDCProviderTestResponse struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	JWKSCount             int    `json:"jwks_count"`
}

// SAMLProviderTestResponse is returned by the SAML metadata/certificate test.
type SAMLProviderTestResponse struct {
	EntityID            string `json:"entity_id"`
	SingleSignOnURL     string `json:"sso_url"`
	SingleLogoutURL     string `json:"slo_url,omitempty"`
	SigningCertificates int    `json:"signing_certificates"`
}
