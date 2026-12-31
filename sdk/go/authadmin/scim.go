package authadmin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// SCIMToken describes a stored SCIM bearer token without its secret.
type SCIMToken struct {
	ID             string  `json:"id"`
	OrganizationID string  `json:"organization_id"`
	Label          string  `json:"label"`
	TokenPrefix    string  `json:"token_prefix"`
	CreatedBy      string  `json:"created_by"`
	LastUsedAt     *string `json:"last_used_at,omitempty"`
	RevokedAt      *string `json:"revoked_at,omitempty"`
	CreatedAt      string  `json:"created_at"`
}

// SCIMTokenList wraps organisation SCIM tokens.
type SCIMTokenList struct {
	Tokens []SCIMToken `json:"tokens"`
}

// CreateSCIMTokenRequest labels a new SCIM bearer token.
type CreateSCIMTokenRequest struct {
	Label string `json:"label"`
}

// SCIMTokenCreation contains a plaintext SCIM token returned exactly once at create or
// rotate time. Treat Token as a secret: never log it or store it in clear text.
type SCIMTokenCreation struct {
	Token string `json:"token"`
	SCIMToken
}

// ListSCIMTokens lists SCIM bearer tokens for the active organisation.
func (c *Client) ListSCIMTokens(ctx context.Context) (*SCIMTokenList, error) {
	var response SCIMTokenList
	if err := c.request(ctx, http.MethodGet, "/admin/scim-tokens", nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateSCIMToken creates a SCIM bearer token and returns its plaintext once.
func (c *Client) CreateSCIMToken(ctx context.Context, req CreateSCIMTokenRequest) (*SCIMTokenCreation, error) {
	var response SCIMTokenCreation
	if err := c.request(ctx, http.MethodPost, "/admin/scim-tokens", nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// RotateSCIMToken rotates a SCIM bearer token and returns the new plaintext once.
func (c *Client) RotateSCIMToken(ctx context.Context, tokenID string) (*SCIMTokenCreation, error) {
	var response SCIMTokenCreation
	path := fmt.Sprintf("/admin/scim-tokens/%s/rotate", url.PathEscape(tokenID))
	if err := c.request(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// RevokeSCIMToken revokes a SCIM bearer token.
func (c *Client) RevokeSCIMToken(ctx context.Context, tokenID string) error {
	path := fmt.Sprintf("/admin/scim-tokens/%s", url.PathEscape(tokenID))
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}
