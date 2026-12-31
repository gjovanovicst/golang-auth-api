// Package scim is the backend-only Go client for the Auth API's SCIM 2.0 provisioning
// surface. It authenticates with an organisation-scoped SCIM bearer token; never ship it
// or its token to browser code.
package scim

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

const (
	// ContentType is the SCIM 2.0 media type used for requests and responses.
	ContentType                 = "application/scim+json; charset=utf-8"
	defaultUserAgent            = "auth-api-go-scim/0.1"
	SchemaUser                  = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup                 = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaList                  = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaError                 = "urn:ietf:params:scim:api:messages:2.0:Error"
	SchemaPatch                 = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaServiceConf           = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	SchemaListResponse          = SchemaList
	SchemaPatchOp               = SchemaPatch
	SchemaServiceProviderConfig = SchemaServiceConf
	SchemaResourceType          = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	SchemaSchema                = "urn:ietf:params:scim:schemas:core:2.0:Schema"
)

// Client is a backend-only SCIM client. It is safe for concurrent use.
type Client struct {
	baseURL   string
	token     string
	http      *http.Client
	userAgent string
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient supplies the HTTP client used for requests.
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

// WithUserAgent overrides the default SCIM SDK User-Agent.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		if strings.TrimSpace(userAgent) != "" {
			c.userAgent = userAgent
		}
	}
}

// New creates a SCIM client for one deployment. The bearer token is sent only in the
// Authorization header and is never included in errors.
func New(baseURL, token string, opts ...Option) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("scim: base URL must be an absolute URL")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("scim: bearer token is required")
	}
	client := &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		token:     token,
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

// APIError is a non-2xx SCIM response. It retains no request headers.
type APIError struct {
	StatusCode int
	Status     string
	SCIMType   string
	Detail     string
	RawBody    []byte
}

func (e *APIError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("scim: HTTP %d: %s", e.StatusCode, e.Detail)
	}
	if e.Status != "" {
		return fmt.Sprintf("scim: HTTP %d: %s", e.StatusCode, e.Status)
	}
	return fmt.Sprintf("scim: HTTP %d", e.StatusCode)
}

// IsStatus reports whether err is a SCIM API error with the given HTTP status.
func IsStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

type rawResponse struct {
	status int
	header http.Header
	body   []byte
}

// MutationOption configures an SCIM create/replace/patch/delete call.
type MutationOption func(*mutationOptions)

type mutationOptions struct {
	ifMatch string
}

// WithIfMatch supplies the SCIM ETag precondition for a replace, patch or delete.
func WithIfMatch(etag string) MutationOption {
	return func(options *mutationOptions) {
		options.ifMatch = strings.TrimSpace(etag)
	}
}

func (c *Client) send(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body any,
	ifMatch string,
) (*rawResponse, error) {
	var reader io.Reader
	contentType := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("scim: encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
		contentType = ContentType
	}
	target := c.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, fmt.Errorf("scim: build request: %w", err)
	}
	request.Header.Set("Accept", ContentType)
	request.Header.Set("User-Agent", c.userAgent)
	request.Header.Set("Authorization", "Bearer "+c.token)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if ifMatch != "" {
		request.Header.Set("If-Match", ifMatch)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("scim: request failed: %w", err)
	}
	defer response.Body.Close()
	rawBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("scim: read response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if c.token != "" {
			rawBody = bytes.ReplaceAll(rawBody, []byte(c.token), []byte("[REDACTED]"))
		}
		apiErr := &APIError{
			StatusCode: response.StatusCode,
			Status:     response.Status,
			RawBody:    rawBody,
		}
		var payload struct {
			Status   string `json:"status"`
			SCIMType string `json:"scimType"`
			Detail   string `json:"detail"`
		}
		if json.Unmarshal(rawBody, &payload) == nil {
			apiErr.Status = payload.Status
			apiErr.SCIMType = payload.SCIMType
			apiErr.Detail = payload.Detail
		}
		if c.token != "" {
			apiErr.Status = strings.ReplaceAll(apiErr.Status, c.token, "[REDACTED]")
			apiErr.Detail = strings.ReplaceAll(apiErr.Detail, c.token, "[REDACTED]")
			apiErr.SCIMType = strings.ReplaceAll(apiErr.SCIMType, c.token, "[REDACTED]")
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
	options ...MutationOption,
) error {
	settings := mutationOptions{}
	for _, option := range options {
		if option != nil {
			option(&settings)
		}
	}
	response, err := c.send(ctx, method, path, query, body, settings.ifMatch)
	if err != nil {
		return err
	}
	if out == nil || len(response.body) == 0 || response.status == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(response.body, out); err != nil {
		return fmt.Errorf("scim: decode response: %w", err)
	}
	return nil
}
