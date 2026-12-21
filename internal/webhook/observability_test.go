package webhook

import (
	"testing"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	"github.com/gjovanovicst/auth_api/pkg/models"
)

func TestDeliveryOutcome(t *testing.T) {
	cases := map[string]struct {
		delivery models.WebhookDelivery
		want     string
	}{
		"success": {
			delivery: models.WebhookDelivery{Success: true, StatusCode: 200},
			want:     metrics.OutcomeSuccess,
		},
		"http error": {
			delivery: models.WebhookDelivery{StatusCode: 500, ErrorMessage: ""},
			want:     metrics.OutcomeHTTPError,
		},
		"transport error": {
			delivery: models.WebhookDelivery{ErrorMessage: "delivery error: connection refused"},
			want:     metrics.OutcomeTransportError,
		},
		"sign error": {
			delivery: models.WebhookDelivery{ErrorMessage: "cannot sign payload: missing key"},
			want:     metrics.OutcomeSignError,
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			if got := deliveryOutcome(&testCase.delivery); got != testCase.want {
				t.Fatalf("got %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestDeadLetterReason(t *testing.T) {
	cases := map[string]struct {
		delivery models.WebhookDelivery
		endpoint models.WebhookEndpoint
		want     string
	}{
		"sign error wins over policy": {
			delivery: models.WebhookDelivery{ErrorMessage: "cannot sign payload: missing key"},
			endpoint: models.WebhookEndpoint{RetryDisabled: true},
			want:     metrics.DeadLetterSignError,
		},
		"retries disabled": {
			delivery: models.WebhookDelivery{StatusCode: 500},
			endpoint: models.WebhookEndpoint{RetryDisabled: true},
			want:     metrics.DeadLetterDisabled,
		},
		"attempts exhausted": {
			delivery: models.WebhookDelivery{StatusCode: 500, Attempt: 5},
			endpoint: models.WebhookEndpoint{MaxAttempts: 5},
			want:     metrics.DeadLetterExhausted,
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			if got := deadLetterReason(&testCase.delivery, testCase.endpoint); got != testCase.want {
				t.Fatalf("got %q, want %q", got, testCase.want)
			}
		})
	}
}
