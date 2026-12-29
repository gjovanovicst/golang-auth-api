package authapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTimeout = 30 * time.Second
	defaultUA      = "auth-api-go-sdk/0.1"
	maxRetries     = 2
)

// Client talks to one Auth API deployment for one application.
type Client struct {
	baseURL   string
	appID     string
	http      *http.Client
	userAgent string
	store     TokenStore

	refreshMu sync.Mutex // serialises refresh attempts across goroutines

	oidcMu   sync.Mutex
	jwksByID map[string]jwksCacheEntry
}

// Option customises a Client.
type Option func(*Client)

// New returns a client for baseURL (for example http://localhost:8080) bound to the
// application appID (the value sent as X-App-ID).
func New(baseURL, appID string, opts ...Option) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("authapi: base URL must be absolute, got %q", baseURL)
	}
	if strings.TrimSpace(appID) == "" {
		return nil, errors.New("authapi: app ID is required")
	}

	client := &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		appID:     appID,
		http:      &http.Client{Timeout: defaultTimeout},
		userAgent: defaultUA,
		store:     NewMemoryTokenStore(),
	}
	for _, opt := range opts {
		opt(client)
	}
	if client.http == nil {
		client.http = &http.Client{Timeout: defaultTimeout}
	}
	if client.store == nil {
		client.store = NewMemoryTokenStore()
	}
	return client, nil
}

// WithHTTPClient replaces the HTTP client (proxy, transport, TLS settings).
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) { c.http = httpClient }
}

// WithTimeout sets the request timeout on a cloned default client.
func WithTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		if timeout > 0 {
			c.http = &http.Client{Timeout: timeout}
		}
	}
}

// WithUserAgent overrides the User-Agent header.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		if strings.TrimSpace(userAgent) != "" {
			c.userAgent = userAgent
		}
	}
}

// WithTokenStore replaces the in-memory token store.
func WithTokenStore(store TokenStore) Option {
	return func(c *Client) {
		if store != nil {
			c.store = store
		}
	}
}

// BaseURL returns the configured base URL without a trailing slash.
func (c *Client) BaseURL() string { return c.baseURL }

// AppID returns the application this client is bound to.
func (c *Client) AppID() string { return c.appID }

// Tokens returns the stored token pair.
func (c *Client) Tokens() (Tokens, bool) { return c.store.Load() }

// SetTokens replaces the stored token pair, for example after an OIDC login.
func (c *Client) SetTokens(tokens Tokens) { c.store.Save(tokens) }

// ClearTokens forgets the stored tokens.
func (c *Client) ClearTokens() { c.store.Clear() }

// request is the internal description of one HTTP call.
type request struct {
	method      string
	path        string
	absoluteURL string // OIDC endpoints come from the discovery document, not the base URL
	body        any
	form        url.Values
	bearer      string
	cookie      string
	rawOut      *[]byte
	headersOut  *http.Header
	skipAppID   bool
	idempotent  bool
}

// doJSON sends an API request with the app context and no bearer token.
func (c *Client) doJSON(ctx context.Context, req request, out any) error {
	req.skipAppID = false
	_, err := c.send(ctx, req, out)
	return err
}

// doAuth sends an API request with the stored access token and refreshes once on 401.
func (c *Client) doAuth(ctx context.Context, req request, out any) error {
	tokens, _ := c.store.Load()
	req.bearer = tokens.AccessToken

	_, err := c.send(ctx, req, out)
	if err == nil || !IsStatus(err, http.StatusUnauthorized) {
		return err
	}
	if tokens.RefreshToken == "" || req.path == "/refresh-token" {
		return err
	}

	if refreshErr := c.refreshTokens(ctx); refreshErr != nil {
		return err
	}

	tokens, _ = c.store.Load()
	req.bearer = tokens.AccessToken
	_, err = c.send(ctx, req, out)
	return err
}

// refreshTokens exchanges the stored refresh token for a new pair.
func (c *Client) refreshTokens(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	stored, ok := c.store.Load()
	if !ok || stored.RefreshToken == "" {
		return errors.New("authapi: no refresh token")
	}

	var response tokenResponse
	_, err := c.send(ctx, request{
		method: http.MethodPost,
		path:   "/refresh-token",
		body:   map[string]string{"refresh_token": stored.RefreshToken},
	}, &response)
	if err != nil {
		return err
	}

	refreshed := response.tokens()
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = stored.RefreshToken
	}
	c.store.Save(refreshed)
	return nil
}

// send performs the request, retries idempotent calls on 429/5xx and maps non-2xx
// responses to *APIError.
func (c *Client) send(ctx context.Context, req request, out any) (int, error) {
	var body io.Reader
	contentType := ""

	switch {
	case req.form != nil:
		body = strings.NewReader(req.form.Encode())
		contentType = "application/x-www-form-urlencoded"
	case req.body != nil:
		encoded, err := json.Marshal(req.body)
		if err != nil {
			return 0, fmt.Errorf("authapi: encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
		contentType = "application/json"
	}

	for attempt := 0; ; attempt++ {
		target := c.baseURL + req.path
		if req.absoluteURL != "" {
			target = req.absoluteURL
		}
		httpReq, err := http.NewRequestWithContext(ctx, req.method, target, body)
		if err != nil {
			return 0, fmt.Errorf("authapi: build request: %w", err)
		}
		if body != nil {
			if seeker, ok := body.(io.Seeker); ok {
				_, _ = seeker.Seek(0, io.SeekStart)
			}
			httpReq.ContentLength = int64(lenOf(body))
		}
		if contentType != "" {
			httpReq.Header.Set("Content-Type", contentType)
		}
		if !req.skipAppID {
			httpReq.Header.Set("X-App-ID", c.appID)
		}
		if req.bearer != "" {
			httpReq.Header.Set("Authorization", "Bearer "+req.bearer)
		}
		if req.cookie != "" {
			httpReq.Header.Set("Cookie", req.cookie)
		}
		httpReq.Header.Set("User-Agent", c.userAgent)
		httpReq.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(httpReq)
		if err != nil {
			if req.idempotent && attempt < maxRetries && retryableTransportError(err) {
				sleepBackoff(ctx, attempt, 0)
				continue
			}
			return 0, fmt.Errorf("authapi: %s %s: %w", req.method, req.path, err)
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return 0, fmt.Errorf("authapi: read response: %w", readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if req.headersOut != nil {
				*req.headersOut = resp.Header.Clone()
			}
			if req.rawOut != nil {
				*req.rawOut = append([]byte(nil), raw...)
				return resp.StatusCode, nil
			}
			if out != nil && len(raw) > 0 {
				if err := json.Unmarshal(raw, out); err != nil {
					return 0, fmt.Errorf("authapi: decode response: %w", err)
				}
			}
			return resp.StatusCode, nil
		}

		if req.idempotent && attempt < maxRetries && retryableStatus(resp.StatusCode) {
			sleepBackoff(ctx, attempt, retryAfter(resp.Header))
			continue
		}

		return resp.StatusCode, newAPIError(resp, raw)
	}
}

// newAPIError builds the error type from a failed response.
func newAPIError(resp *http.Response, raw []byte) *APIError {
	message := strings.TrimSpace(string(raw))
	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil {
		switch {
		case payload.Error != "":
			message = payload.Error
		case payload.Message != "":
			message = payload.Message
		}
	}
	if message == "" {
		message = http.StatusText(resp.StatusCode)
	}

	requestID := resp.Header.Get("X-Request-ID")
	if requestID == "" {
		requestID = resp.Header.Get("X-Request-Id")
	}

	return &APIError{
		StatusCode: resp.StatusCode,
		Message:    message,
		RequestID:  requestID,
		RawBody:    raw,
	}
}

func retryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func retryableTransportError(err error) bool {
	// Context cancellation and deadline errors must not be retried.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return true
}

func retryAfter(header http.Header) time.Duration {
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		return time.Until(when)
	}
	return 0
}

func sleepBackoff(ctx context.Context, attempt int, minimum time.Duration) {
	delay := time.Duration(200*(1<<attempt)) * time.Millisecond
	if minimum > delay {
		delay = minimum
	}
	if delay > 5*time.Second {
		delay = 5 * time.Second
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// tokenResponse is the wire shape shared by login, 2FA verification and refresh.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func (t tokenResponse) tokens() Tokens {
	return Tokens{
		AccessToken:  t.AccessToken,
		RefreshToken: t.RefreshToken,
		ExpiresAt:    jwtExpiry(t.AccessToken),
	}
}

// jwtExpiry reads the exp claim from a JWT without verifying it. The value is used only
// to avoid obviously stale tokens; the API remains the authority.
func jwtExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0)
}

func lenOf(reader io.Reader) int {
	if seeker, ok := reader.(io.Seeker); ok {
		current, _ := seeker.Seek(0, io.SeekCurrent)
		end, _ := seeker.Seek(0, io.SeekEnd)
		_, _ = seeker.Seek(current, io.SeekStart)
		return int(end)
	}
	return 0
}
