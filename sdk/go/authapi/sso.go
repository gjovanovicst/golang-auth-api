package authapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// SSOProvider is the public, non-secret provider shape returned by the enterprise SSO
// discovery endpoint.
type SSOProvider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// SSOProviderList is the response from GET /auth/sso/{app_id}/providers.
type SSOProviderList struct {
	Providers   []SSOProvider `json:"providers"`
	SSORequired bool          `json:"sso_required"`
}

// SSOProviders returns the enabled enterprise SSO providers for this client's application
// and whether the application policy requires SSO.
func (c *Client) SSOProviders(ctx context.Context) (*SSOProviderList, error) {
	var result SSOProviderList
	if err := c.doJSON(ctx, request{
		method:     http.MethodGet,
		path:       "/auth/sso/" + url.PathEscape(c.appID) + "/providers",
		idempotent: true,
	}, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// SSOStartURL builds the browser URL that starts an enterprise SSO login. It does not make
// a request: the browser must visit the URL so the API can set its state-binding cookie and
// redirect to the organisation's identity provider. redirectURI may be empty.
func (c *Client) SSOStartURL(providerID, redirectURI string) (string, error) {
	if providerID == "" {
		return "", errors.New("authapi: SSO provider ID is required")
	}
	u := c.baseURL + "/auth/sso/" + url.PathEscape(c.appID) + "/" + url.PathEscape(providerID) + "/start"
	if redirectURI != "" {
		u += "?redirect_uri=" + url.QueryEscape(redirectURI)
	}
	return u, nil
}

// ExchangeSSO redeems the one-time sso_code returned to the frontend after an enterprise
// SSO callback for normal Auth API tokens. The exchange is bound to the browser that
// started the login, so the configured HTTP client must preserve that browser's cookies
// (for example an http.CookieJar).
func (c *Client) ExchangeSSO(ctx context.Context, code string) (Tokens, error) {
	return c.exchangeSSO(ctx, code, "")
}

// ExchangeSSOWithCookie is the explicit form of ExchangeSSO for a BFF or server-side
// caller that forwards the browser's cookie header (specifically the API's
// org_sso_state_nonce cookie) from the login flow.
func (c *Client) ExchangeSSOWithCookie(ctx context.Context, code, cookieHeader string) (Tokens, error) {
	return c.exchangeSSO(ctx, code, cookieHeader)
}

func (c *Client) exchangeSSO(ctx context.Context, code, cookieHeader string) (Tokens, error) {
	if code == "" {
		return Tokens{}, errors.New("authapi: SSO code is required")
	}
	var response tokenResponse
	if _, err := c.send(ctx, request{
		method: http.MethodPost,
		path:   "/auth/sso/exchange",
		cookie: cookieHeader,
		body:   map[string]string{"code": code},
	}, &response); err != nil {
		return Tokens{}, fmt.Errorf("authapi: exchange SSO code: %w", err)
	}
	tokens := response.tokens()
	if tokens.AccessToken == "" {
		return Tokens{}, errors.New("authapi: SSO exchange response carried no access token")
	}
	c.store.Save(tokens)
	return tokens, nil
}
