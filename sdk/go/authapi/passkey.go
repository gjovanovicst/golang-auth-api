package authapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// Passkey is the metadata for one registered passkey. Credential public keys and private
// keys are never returned to the client.
type Passkey struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	CreatedAt      string   `json:"created_at"`
	LastUsedAt     string   `json:"last_used_at,omitempty"`
	BackupEligible bool     `json:"backup_eligible"`
	BackupState    bool     `json:"backup_state"`
	Transports     []string `json:"transports"`
}

// Passkeys lists the authenticated user's registered passkeys for this application.
func (c *Client) Passkeys(ctx context.Context) ([]Passkey, error) {
	var response struct {
		Passkeys []Passkey `json:"passkeys"`
	}
	if err := c.doAuth(ctx, request{
		method:     http.MethodGet,
		path:       "/passkeys",
		idempotent: true,
	}, &response); err != nil {
		return nil, err
	}
	return response.Passkeys, nil
}

// RenamePasskey changes the friendly name of one registered passkey.
func (c *Client) RenamePasskey(ctx context.Context, id, name string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("authapi: passkey ID is required")
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("authapi: passkey name is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodPut,
		path:   "/passkeys/" + url.PathEscape(id),
		body:   map[string]string{"name": name},
	}, nil)
}

// DeletePasskey removes one registered passkey.
func (c *Client) DeletePasskey(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("authapi: passkey ID is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodDelete,
		path:   "/passkeys/" + url.PathEscape(id),
	}, nil)
}
