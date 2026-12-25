package dto

import "time"

// SCIMTokenResponse describes a stored SCIM bearer token without its secret.
type SCIMTokenResponse struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id"`
	Label          string     `json:"label"`
	TokenPrefix    string     `json:"token_prefix"`
	CreatedBy      string     `json:"created_by"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// CreateSCIMTokenRequest creates a SCIM bearer token for the active organisation.
type CreateSCIMTokenRequest struct {
	Label string `json:"label" validate:"required,max=255"`
}

// CreateSCIMTokenResponse is returned once at creation/rotation and is the only response
// that contains the plaintext token.
type CreateSCIMTokenResponse struct {
	Token string `json:"token"`
	SCIMTokenResponse
}
