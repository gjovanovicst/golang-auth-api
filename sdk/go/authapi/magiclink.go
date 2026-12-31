package authapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// RequestMagicLink asks the API to email a single-use magic-link login token. The API
// always answers success to avoid revealing whether the email is registered.
func (c *Client) RequestMagicLink(ctx context.Context, email string) error {
	return c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/magic-link/request",
		body:   map[string]string{"email": email},
	}, nil)
}

// VerifyMagicLink exchanges a magic-link token for tokens and stores them. The optional
// appID mirrors the API's app_id override for links opened while the frontend is bound to
// another application; when omitted the client's app ID is used.
func (c *Client) VerifyMagicLink(ctx context.Context, token string, appID ...string) (*Tokens, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("authapi: magic link token is required")
	}
	body := map[string]string{"token": token}
	if len(appID) > 0 && strings.TrimSpace(appID[0]) != "" {
		body["app_id"] = strings.TrimSpace(appID[0])
	}

	var response tokenResponse
	if err := c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/magic-link/verify",
		body:   body,
	}, &response); err != nil {
		return nil, err
	}
	tokens := response.tokens()
	if tokens.AccessToken == "" {
		return nil, errors.New("authapi: magic link response carried no access token")
	}
	c.store.Save(tokens)
	return &tokens, nil
}
