package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// renderWebhookDeliveries executes the delivery modal fragment and returns its HTML.
func renderWebhookDeliveries(t *testing.T, data map[string]interface{}) string {
	t.Helper()

	renderer, err := NewRenderer()
	if err != nil {
		t.Fatalf("failed to build renderer: %v", err)
	}

	tmpl, ok := renderer.templates["webhook_deliveries"]
	if !ok {
		t.Fatal("webhook_deliveries template is not registered")
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "webhook_deliveries", data); err != nil {
		t.Fatalf("failed to render webhook_deliveries: %v", err)
	}
	return buf.String()
}

func TestWebhookDeliveriesRendersFiltersAndBadges(t *testing.T) {
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	nextRetry := time.Now().Add(30 * time.Second)

	data := map[string]interface{}{
		"Endpoint": &models.WebhookEndpoint{
			ID:        endpointID,
			EventType: "user.registered",
			URL:       "https://example.com/hook",
		},
		"Deliveries": []models.WebhookDelivery{
			{ID: uuid.New(), Attempt: 1, Success: true, StatusCode: 200, LatencyMs: 42, CreatedAt: time.Now()},
			{ID: uuid.New(), Attempt: 2, Success: false, DeadLetter: true, ErrorMessage: "connection refused", CreatedAt: time.Now()},
			{ID: uuid.New(), Attempt: 1, Success: false, NextRetryAt: &nextRetry, CreatedAt: time.Now()},
		},
		"Page":            1,
		"TotalPages":      2,
		"Total":           3,
		"Status":          "failed",
		"Search":          "timeout",
		"From":            "2026-12-01",
		"To":              "2026-12-10",
		"FilterQuery":     "&status=failed&q=timeout",
		"DeadLetterCount": 1,
		"CSRFToken":       "csrf-token",
	}

	html := renderWebhookDeliveries(t, data)

	wants := []string{
		// filter controls keep their current values
		`<option value="failed" selected>Failed</option>`,
		`value="timeout"`,
		`value="2026-12-01"`,
		`value="2026-12-10"`,
		// one badge per outcome
		"Success</span>",
		"Dead letter</span>",
		"Pending</span>",
		// next retry is surfaced for the pending attempt
		"Next retry",
		// redeliver actions carry the endpoint, filters and page
		"/gui/webhooks/deliveries/",
		"/redeliver?endpoint_id=11111111-1111-1111-1111-111111111111&amp;status=failed&amp;q=timeout&amp;page=1",
		"/gui/webhooks/11111111-1111-1111-1111-111111111111/redeliver-failed?page=1&amp;status=failed&amp;q=timeout",
		// pagination keeps the filters
		"deliveries?page=2&amp;status=failed&amp;q=timeout",
	}
	for _, want := range wants {
		if !strings.Contains(html, want) {
			t.Errorf("rendered modal does not contain %q", want)
		}
	}
}

func TestWebhookDeliveriesEmptyStateWithFilters(t *testing.T) {
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	html := renderWebhookDeliveries(t, map[string]interface{}{
		"Endpoint": &models.WebhookEndpoint{ID: endpointID, EventType: "user.registered", URL: "https://example.com/hook"},
		"Page":     1, "TotalPages": 0, "Total": 0,
		"Status":    "dead_letter",
		"Filtered":  true,
		"CSRFToken": "csrf-token",
	})

	if !strings.Contains(html, "No deliveries match the current filters.") {
		t.Error("expected the filtered empty state message")
	}
	if strings.Contains(html, "Retry all failed") {
		t.Error("the bulk retry button must not render when nothing failed")
	}
}

func TestWebhookDeliveriesRendersErrorAlert(t *testing.T) {
	html := renderWebhookDeliveries(t, map[string]interface{}{
		"Error": "Failed to load delivery history",
	})

	if !strings.Contains(html, "Failed to load delivery history") {
		t.Error("expected the error message to be rendered")
	}
}

func TestWebhookDeliveriesRendersFlash(t *testing.T) {
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	html := renderWebhookDeliveries(t, map[string]interface{}{
		"Endpoint": &models.WebhookEndpoint{ID: endpointID, EventType: "user.registered", URL: "https://example.com/hook"},
		"Flash":    "Redelivery queued: attempt #1 for user.registered.",
		"Page":     1, "TotalPages": 0, "Total": 0,
		"CSRFToken": "csrf-token",
	})

	if !strings.Contains(html, "Redelivery queued") {
		t.Error("expected the flash message to be rendered")
	}
}
