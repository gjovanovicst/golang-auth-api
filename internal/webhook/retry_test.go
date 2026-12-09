package webhook

import (
	"errors"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func TestRetryPolicyWithDefaults(t *testing.T) {
	got := RetryPolicy{}.WithDefaults()

	if got.MaxAttempts != DefaultMaxAttempts {
		t.Fatalf("max attempts: got %d, want %d", got.MaxAttempts, DefaultMaxAttempts)
	}
	if got.RequestTimeoutSeconds != DefaultTimeoutSeconds {
		t.Fatalf("timeout: got %d, want %d", got.RequestTimeoutSeconds, DefaultTimeoutSeconds)
	}
	if got.Backoff != BackoffExponential {
		t.Fatalf("backoff: got %q, want %q", got.Backoff, BackoffExponential)
	}
}

func TestRetryPolicyWithDefaultsKeepsExplicitValues(t *testing.T) {
	in := RetryPolicy{MaxAttempts: 3, RequestTimeoutSeconds: 30, Backoff: BackoffLinear}
	got := in.WithDefaults()

	if got.MaxAttempts != 3 || got.RequestTimeoutSeconds != 30 || got.Backoff != BackoffLinear {
		t.Fatalf("explicit values were overwritten: %+v", got)
	}
}

func TestValidateRetryPolicy(t *testing.T) {
	valid := DefaultRetryPolicy()
	if err := ValidateRetryPolicy(valid); err != nil {
		t.Fatalf("default policy should be valid: %v", err)
	}

	cases := map[string]RetryPolicy{
		"zero attempts":     {MaxAttempts: 0, RequestTimeoutSeconds: 10, Backoff: BackoffExponential},
		"too many attempts": {MaxAttempts: 11, RequestTimeoutSeconds: 10, Backoff: BackoffExponential},
		"zero timeout":      {MaxAttempts: 5, RequestTimeoutSeconds: 0, Backoff: BackoffExponential},
		"timeout too long":  {MaxAttempts: 5, RequestTimeoutSeconds: 61, Backoff: BackoffExponential},
		"unknown backoff":   {MaxAttempts: 5, RequestTimeoutSeconds: 10, Backoff: "jitter"},
	}

	for name, policy := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ValidateRetryPolicy(policy); err == nil {
				t.Fatalf("expected an error for %+v", policy)
			}
		})
	}
}

func TestRetryPolicyTimeout(t *testing.T) {
	if got := (RetryPolicy{RequestTimeoutSeconds: 30}).Timeout(); got != 30*time.Second {
		t.Fatalf("timeout: got %s, want 30s", got)
	}
	if got := (RetryPolicy{}).Timeout(); got != DefaultTimeoutSeconds*time.Second {
		t.Fatalf("zero timeout should fall back to the default, got %s", got)
	}
}

func TestRetryPolicyDelays(t *testing.T) {
	// Exponential is the historical behaviour: 2^attempt seconds.
	exponential := RetryPolicy{MaxAttempts: 5, Backoff: BackoffExponential}
	if got := exponential.delay(1); got != 2*time.Second {
		t.Fatalf("exponential attempt 1: got %s, want 2s", got)
	}
	if got := exponential.delay(4); got != 16*time.Second {
		t.Fatalf("exponential attempt 4: got %s, want 16s", got)
	}
	if got := exponential.delay(20); got != maxRetryDelay {
		t.Fatalf("exponential delay must cap at %s, got %s", maxRetryDelay, got)
	}

	linear := RetryPolicy{MaxAttempts: 10, Backoff: BackoffLinear}
	if got := linear.delay(2); got != 60*time.Second {
		t.Fatalf("linear attempt 2: got %s, want 60s", got)
	}

	fixed := RetryPolicy{MaxAttempts: 10, Backoff: BackoffFixed}
	if got := fixed.delay(1); got != fixedRetryDelay {
		t.Fatalf("fixed attempt 1: got %s, want %s", got, fixedRetryDelay)
	}
	if fixed.delay(1) != fixed.delay(5) {
		t.Fatal("fixed backoff must not grow with the attempt number")
	}
}

func TestNextRetryAtStopsOnExhaustion(t *testing.T) {
	policy := RetryPolicy{MaxAttempts: 3, Backoff: BackoffExponential, RequestTimeoutSeconds: 10}

	for attempt := 1; attempt < 3; attempt++ {
		next, allowed := policy.NextRetryAt(attempt)
		if !allowed {
			t.Fatalf("attempt %d should be retried", attempt)
		}
		if next.Before(time.Now().UTC()) {
			t.Fatalf("attempt %d scheduled in the past: %s", attempt, next)
		}
	}

	if _, allowed := policy.NextRetryAt(3); allowed {
		t.Fatal("the last attempt must not schedule another retry")
	}
}

func TestNextRetryAtDisabled(t *testing.T) {
	policy := RetryPolicy{MaxAttempts: 5, Backoff: BackoffExponential, Disabled: true}
	if _, allowed := policy.NextRetryAt(1); allowed {
		t.Fatal("disabled retries must never schedule a next attempt")
	}
}

func TestApplyRetryPolicyMarksDeadLetter(t *testing.T) {
	policy := RetryPolicy{MaxAttempts: 2, Backoff: BackoffFixed, RequestTimeoutSeconds: 10}

	first := &models.WebhookDelivery{Attempt: 1}
	applyRetryPolicy(first, policy)
	if first.NextRetryAt == nil {
		t.Fatal("first failure should schedule a retry")
	}
	if first.DeadLetter {
		t.Fatal("first failure must not be a dead letter")
	}

	final := &models.WebhookDelivery{Attempt: 2}
	applyRetryPolicy(final, policy)
	if final.NextRetryAt != nil {
		t.Fatal("the final attempt must not schedule a retry")
	}
	if !final.DeadLetter {
		t.Fatal("the final attempt must be marked as a dead letter")
	}
}

func TestEndpointRetryPolicy(t *testing.T) {
	ep := models.WebhookEndpoint{
		MaxAttempts:           7,
		RequestTimeoutSeconds: 45,
		Backoff:               BackoffLinear,
		RetryDisabled:         true,
	}

	policy := endpointPolicy(ep)
	if policy.MaxAttempts != 7 || policy.RequestTimeoutSeconds != 45 || policy.Backoff != BackoffLinear || !policy.Disabled {
		t.Fatalf("endpoint policy was not mapped: %+v", policy)
	}
}

func TestRegisterEndpointRejectsInvalidPolicy(t *testing.T) {
	// Validation must run before any database access, so a zero Repository is fine.
	svc := &Service{repo: nil}

	_, _, err := svc.RegisterEndpoint(uuid.UUID{}, "user.registered", "https://example.com/hook",
		RetryPolicy{MaxAttempts: 99, RequestTimeoutSeconds: 10, Backoff: BackoffExponential})
	if err == nil {
		t.Fatal("expected validation to reject 99 attempts")
	}

	_, _, err = svc.RegisterEndpoint(uuid.UUID{}, "user.registered", "https://example.com/hook",
		RetryPolicy{MaxAttempts: 5, RequestTimeoutSeconds: 10, Backoff: "jitter"})
	if err == nil {
		t.Fatal("expected validation to reject an unknown backoff")
	}
}

func TestValidateRetryPolicyErrorMessages(t *testing.T) {
	err := ValidateRetryPolicy(RetryPolicy{MaxAttempts: 0, RequestTimeoutSeconds: 10, Backoff: BackoffFixed})
	if err == nil || errors.Is(err, ErrEncryptionKeyMissing) {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := err.Error(); got == "" {
		t.Fatal("validation errors must be human readable")
	}
}
