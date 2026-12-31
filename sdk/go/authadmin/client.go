// Package authadmin is a backend-only Go client for the Auth API admin surface.
// It is intentionally separate from the public authapi browser/server SDK: admin keys
// must never be embedded in browser code.
package authadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultUserAgent = "auth-api-go-admin/0.2"

// Client is a backend-only admin API client. It is safe for concurrent use.
type Client struct {
	baseURL   string
	adminKey  string
	orgID     string
	http      *http.Client
	userAgent string
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient supplies the HTTP client used for requests. The caller owns its
// connection pool and timeout settings.
func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) {
		if client != nil {
			c.http = client
		}
	}
}

// WithTimeout sets the timeout on the client's default HTTP client.
func WithTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		c.http.Timeout = timeout
	}
}

// WithUserAgent overrides the default admin SDK User-Agent.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		if strings.TrimSpace(userAgent) != "" {
			c.userAgent = userAgent
		}
	}
}

// WithOrganizationID sets the optional X-Organization-ID header used for tenancy-scoped
// admin calls. It can also be applied to one call with Client.WithOrganization.
func WithOrganizationID(organizationID string) Option {
	return func(c *Client) {
		c.orgID = strings.TrimSpace(organizationID)
	}
}

// New creates a backend-only admin client for one Auth API deployment. The admin key is
// sent only in X-Admin-API-Key and is never included in errors or user agents.
func New(baseURL, adminKey string, opts ...Option) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("authadmin: base URL must be an absolute URL")
	}
	if strings.TrimSpace(adminKey) == "" {
		return nil, errors.New("authadmin: admin API key is required")
	}
	client := &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		adminKey:  adminKey,
		http:      &http.Client{Timeout: 30 * time.Second},
		userAgent: defaultUserAgent,
	}
	for _, option := range opts {
		if option != nil {
			option(client)
		}
	}
	return client, nil
}

// WithOrganization returns a shallow copy scoped to organizationID for the next calls.
// The original client is unchanged; use client.WithOrganization(id).ListTeams(...).
func (c *Client) WithOrganization(organizationID string) *Client {
	clone := *c
	clone.orgID = strings.TrimSpace(organizationID)
	return &clone
}

// APIError is a non-2xx admin API response. It deliberately does not retain request
// headers, so admin keys are never exposed through an error value.
type APIError struct {
	StatusCode int
	Message    string
	RequestID  string
	RawBody    []byte
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("authadmin: HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("authadmin: HTTP %d: %s", e.StatusCode, e.Message)
}

// IsStatus reports whether err is an admin API error with the given HTTP status.
func IsStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

type rawResponse struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) send(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body io.Reader,
	contentType string,
) (*rawResponse, error) {
	target := c.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, fmt.Errorf("authadmin: build request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", c.userAgent)
	request.Header.Set("X-Admin-API-Key", c.adminKey)
	if c.orgID != "" {
		request.Header.Set("X-Organization-ID", c.orgID)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("authadmin: request failed: %w", err)
	}
	defer response.Body.Close()
	rawBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("authadmin: read response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// Never retain the admin key if a proxy or server echoes it into an error body.
		if c.adminKey != "" {
			rawBody = bytes.ReplaceAll(rawBody, []byte(c.adminKey), []byte("[REDACTED]"))
		}
		apiErr := &APIError{
			StatusCode: response.StatusCode,
			Message:    response.Status,
			RequestID:  response.Header.Get("X-Request-ID"),
			RawBody:    rawBody,
		}
		var payload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(rawBody, &payload) == nil {
			if payload.Error != "" {
				apiErr.Message = payload.Error
			} else if payload.Message != "" {
				apiErr.Message = payload.Message
			}
		}
		if c.adminKey != "" {
			apiErr.Message = strings.ReplaceAll(apiErr.Message, c.adminKey, "[REDACTED]")
		}
		return nil, apiErr
	}
	return &rawResponse{status: response.StatusCode, header: response.Header, body: rawBody}, nil
}

func (c *Client) request(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body any,
	out any,
) error {
	var reader io.Reader
	contentType := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("authadmin: encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
		contentType = "application/json"
	}
	response, err := c.send(ctx, method, path, query, reader, contentType)
	if err != nil {
		return err
	}
	if out == nil || len(response.body) == 0 || response.status == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(response.body, out); err != nil {
		return fmt.Errorf("authadmin: decode response: %w", err)
	}
	return nil
}

// ListOptions are the common optional list query parameters.
type ListOptions struct {
	Page     int
	PageSize int
	Search   string
}

func (o ListOptions) query(includeSearch bool) url.Values {
	values := url.Values{}
	if o.Page > 0 {
		values.Set("page", fmt.Sprintf("%d", o.Page))
	}
	if o.PageSize > 0 {
		values.Set("page_size", fmt.Sprintf("%d", o.PageSize))
	}
	if includeSearch && strings.TrimSpace(o.Search) != "" {
		values.Set("search", strings.TrimSpace(o.Search))
	}
	return values
}
