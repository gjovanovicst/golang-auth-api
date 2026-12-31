package authadmin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// WebhookEndpoint is one registered webhook endpoint. Its secret is not included.
type WebhookEndpoint struct {
	ID                    string `json:"id"`
	AppID                 string `json:"app_id"`
	EventType             string `json:"event_type"`
	URL                   string `json:"url"`
	IsActive              bool   `json:"is_active"`
	MaxAttempts           int    `json:"max_attempts"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	Backoff               string `json:"backoff"`
	RetryDisabled         bool   `json:"retry_disabled"`
	CreatedAt             string `json:"created_at"`
	UpdatedAt             string `json:"updated_at"`
}

// WebhookEndpointList is a paginated webhook endpoint list.
type WebhookEndpointList struct {
	Endpoints []WebhookEndpoint `json:"endpoints"`
	Total     int64             `json:"total"`
	Page      int               `json:"page"`
	PageSize  int               `json:"page_size"`
}

// CreateWebhookRequest registers a webhook endpoint. Optional retry fields use API
// defaults when omitted.
type CreateWebhookRequest struct {
	EventType             string `json:"event_type"`
	URL                   string `json:"url"`
	MaxAttempts           *int   `json:"max_attempts,omitempty"`
	RequestTimeoutSeconds *int   `json:"request_timeout_seconds,omitempty"`
	Backoff               string `json:"backoff,omitempty"`
	RetryDisabled         bool   `json:"retry_disabled,omitempty"`
}

// WebhookSecretResult contains a plaintext webhook signing secret returned once at
// create or rotate time. Treat Secret as a secret; never log it in clear text.
type WebhookSecretResult struct {
	Endpoint WebhookEndpoint `json:"endpoint"`
	Secret   string          `json:"secret"`
}

// ToggleWebhookRequest enables or disables an endpoint.
type ToggleWebhookRequest struct {
	IsActive bool `json:"is_active"`
}

// WebhookDelivery is one delivery attempt.
type WebhookDelivery struct {
	ID           string  `json:"id"`
	EndpointID   string  `json:"endpoint_id"`
	AppID        string  `json:"app_id"`
	EventType    string  `json:"event_type"`
	Attempt      int     `json:"attempt"`
	StatusCode   int     `json:"status_code"`
	ResponseBody string  `json:"response_body"`
	LatencyMs    int64   `json:"latency_ms"`
	Success      bool    `json:"success"`
	ErrorMessage string  `json:"error_message,omitempty"`
	NextRetryAt  *string `json:"next_retry_at,omitempty"`
	DeadLetter   bool    `json:"dead_letter"`
	CreatedAt    string  `json:"created_at"`
}

// WebhookDeliveryList is a paginated delivery list.
type WebhookDeliveryList struct {
	Deliveries []WebhookDelivery `json:"deliveries"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"page_size"`
}

// WebhookDeliveryQuery filters delivery lists.
type WebhookDeliveryQuery struct {
	ListOptions
	Status    string
	EventType string
	Query     string
	From      string
	To        string
}

func (q WebhookDeliveryQuery) values() url.Values {
	values := q.ListOptions.query(false)
	if q.Status != "" {
		values.Set("status", q.Status)
	}
	if q.EventType != "" {
		values.Set("event_type", q.EventType)
	}
	if q.Query != "" {
		values.Set("q", q.Query)
	}
	if q.From != "" {
		values.Set("from", q.From)
	}
	if q.To != "" {
		values.Set("to", q.To)
	}
	return values
}

// WebhookRedeliver reports the attempt queued by a manual redelivery.
type WebhookRedeliver struct {
	Queued          bool   `json:"queued"`
	DeliveryID      string `json:"delivery_id"`
	RedeliveredFrom string `json:"redelivered_from"`
	EndpointID      string `json:"endpoint_id"`
	EventType       string `json:"event_type"`
	Attempt         int    `json:"attempt"`
}

// WebhookBulkRedeliver reports how many failed events were queued.
type WebhookBulkRedeliver struct {
	EndpointID string `json:"endpoint_id"`
	Queued     int    `json:"queued"`
}

// ListWebhookEndpoints lists webhook endpoints across applications.
func (c *Client) ListWebhookEndpoints(ctx context.Context, opts ListOptions) (*WebhookEndpointList, error) {
	var response WebhookEndpointList
	if err := c.request(ctx, http.MethodGet, "/admin/webhooks", opts.query(false), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateWebhookEndpoint registers an endpoint for an application and returns its secret
// once. The caller must store the secret securely; it cannot be retrieved again.
func (c *Client) CreateWebhookEndpoint(
	ctx context.Context,
	appID string,
	req CreateWebhookRequest,
) (*WebhookSecretResult, error) {
	var response WebhookSecretResult
	path := fmt.Sprintf("/admin/webhooks/apps/%s", url.PathEscape(appID))
	if err := c.request(ctx, http.MethodPost, path, nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ListWebhookEndpointsByApp lists endpoints registered for one application.
func (c *Client) ListWebhookEndpointsByApp(
	ctx context.Context,
	appID string,
	opts ListOptions,
) (*WebhookEndpointList, error) {
	var response WebhookEndpointList
	path := fmt.Sprintf("/admin/webhooks/apps/%s", url.PathEscape(appID))
	if err := c.request(ctx, http.MethodGet, path, opts.query(false), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ToggleWebhookEndpoint enables or disables an endpoint.
func (c *Client) ToggleWebhookEndpoint(ctx context.Context, endpointID string, active bool) error {
	path := fmt.Sprintf("/admin/webhooks/%s/toggle", url.PathEscape(endpointID))
	return c.request(ctx, http.MethodPut, path, nil, ToggleWebhookRequest{IsActive: active}, nil)
}

// DeleteWebhookEndpoint soft-deletes an endpoint.
func (c *Client) DeleteWebhookEndpoint(ctx context.Context, endpointID string) error {
	path := fmt.Sprintf("/admin/webhooks/%s", url.PathEscape(endpointID))
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// RotateWebhookEndpointSecret rotates the signing secret and returns the new secret once.
func (c *Client) RotateWebhookEndpointSecret(
	ctx context.Context,
	endpointID string,
) (*WebhookSecretResult, error) {
	var response WebhookSecretResult
	path := fmt.Sprintf("/admin/webhooks/%s/rotate", url.PathEscape(endpointID))
	if err := c.request(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ListWebhookDeliveriesByEndpoint lists delivery attempts for one endpoint.
func (c *Client) ListWebhookDeliveriesByEndpoint(
	ctx context.Context,
	endpointID string,
	query WebhookDeliveryQuery,
) (*WebhookDeliveryList, error) {
	var response WebhookDeliveryList
	path := fmt.Sprintf("/admin/webhooks/%s/deliveries", url.PathEscape(endpointID))
	if err := c.request(ctx, http.MethodGet, path, query.values(), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ListWebhookDeliveriesByApp lists delivery attempts across one application's endpoints.
func (c *Client) ListWebhookDeliveriesByApp(
	ctx context.Context,
	appID string,
	query WebhookDeliveryQuery,
) (*WebhookDeliveryList, error) {
	var response WebhookDeliveryList
	path := fmt.Sprintf("/admin/webhooks/apps/%s/deliveries", url.PathEscape(appID))
	if err := c.request(ctx, http.MethodGet, path, query.values(), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// RedeliverWebhookDelivery queues a stored delivery payload as a new attempt.
func (c *Client) RedeliverWebhookDelivery(ctx context.Context, deliveryID string) (*WebhookRedeliver, error) {
	var response WebhookRedeliver
	path := fmt.Sprintf("/admin/webhooks/deliveries/%s/redeliver", url.PathEscape(deliveryID))
	if err := c.request(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// RedeliverFailedWebhookDeliveries queues one new attempt per permanently failed event of
// an endpoint.
func (c *Client) RedeliverFailedWebhookDeliveries(
	ctx context.Context,
	endpointID string,
) (*WebhookBulkRedeliver, error) {
	var response WebhookBulkRedeliver
	path := fmt.Sprintf("/admin/webhooks/%s/redeliver-failed", url.PathEscape(endpointID))
	if err := c.request(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}
