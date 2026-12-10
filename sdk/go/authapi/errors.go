// Package authapi is a small, dependency-free Go client for the Auth API.
//
// It covers the flows an application actually needs: registration and email
// verification, password login with a 2FA challenge, refresh-token rotation, logout,
// profile reads, TOTP enrolment, and the OIDC relying-party helpers (discovery,
// authorize URL with PKCE, code exchange, userinfo and a cached JWKS).
//
// The client is safe for concurrent use once constructed. Tokens live in a
// TokenStore (in-memory by default) and are refreshed automatically when a request
// comes back 401 and a refresh token is available.
package authapi

import (
	"errors"
	"fmt"
)

// APIError is returned for every non-2xx response. It keeps the HTTP status, the API's
// error string, the request ID (when the server sends one) and the raw body, so callers
// can branch on StatusCode without parsing strings.
type APIError struct {
	StatusCode int
	Message    string
	RequestID  string
	RawBody    []byte
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.RequestID != "" {
		return fmt.Sprintf("authapi: %d %s (request %s)", e.StatusCode, e.Message, e.RequestID)
	}
	return fmt.Sprintf("authapi: %d %s", e.StatusCode, e.Message)
}

// IsStatus reports whether err is an APIError with the given HTTP status.
func IsStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

// errNoTokens is returned when a successful response still carried no access token.
var errNoTokens = errors.New("authapi: the response carried no access token")
