package authapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// Session is an active login session shown in the account's security settings.
type Session struct {
	ID         string `json:"id"`
	IPAddress  string `json:"ip_address"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  string `json:"created_at"`
	LastActive string `json:"last_active"`
	IsCurrent  bool   `json:"is_current"`
}

// Sessions lists the authenticated user's active sessions for this application. The
// current session is marked with IsCurrent.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	var response struct {
		Sessions []Session `json:"sessions"`
	}
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/sessions", idempotent: true}, &response); err != nil {
		return nil, err
	}
	return response.Sessions, nil
}

// RevokeSession logs out one session by ID. The API rejects revoking the current session
// through this endpoint; use Logout for that.
func (c *Client) RevokeSession(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("authapi: session ID is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodDelete,
		path:   "/sessions/" + url.PathEscape(id),
	}, nil)
}

// RevokeAllSessions logs out every session except the current one.
func (c *Client) RevokeAllSessions(ctx context.Context) error {
	return c.doAuth(ctx, request{method: http.MethodDelete, path: "/sessions"}, nil)
}
