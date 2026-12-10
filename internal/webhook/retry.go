package webhook

import (
	"fmt"
	"math"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
)

// Backoff curves supported by an endpoint. The default is exponential, which is
// what the service used for every endpoint before retry policies existed.
const (
	BackoffFixed       = "fixed"
	BackoffLinear      = "linear"
	BackoffExponential = "exponential"
)

// Bounds enforced by ValidateRetryPolicy and by the API and GUI forms.
const (
	DefaultMaxAttempts     = 5
	DefaultTimeoutSeconds  = 10
	MinAttempts            = 1
	MaxAttempts            = 10
	MinTimeoutSeconds      = 1
	MaxTimeoutSeconds      = 60
	fixedRetryDelay        = 60 * time.Second
	linearRetryStep        = 30 * time.Second
	maxRetryDelay          = time.Hour
	secondsPerAttemptPower = 2
)

// RetryPolicy describes how a single endpoint is called and retried.
type RetryPolicy struct {
	MaxAttempts           int
	RequestTimeoutSeconds int
	Backoff               string
	Disabled              bool
}

// DefaultRetryPolicy preserves the behaviour every endpoint had before policies
// were configurable: five attempts, ten-second timeout, exponential backoff.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:           DefaultMaxAttempts,
		RequestTimeoutSeconds: DefaultTimeoutSeconds,
		Backoff:               BackoffExponential,
	}
}

// WithDefaults fills the zero values so an API caller can send only what it changes.
func (p RetryPolicy) WithDefaults() RetryPolicy {
	if p.MaxAttempts == 0 {
		p.MaxAttempts = DefaultMaxAttempts
	}
	if p.RequestTimeoutSeconds == 0 {
		p.RequestTimeoutSeconds = DefaultTimeoutSeconds
	}
	if p.Backoff == "" {
		p.Backoff = BackoffExponential
	}
	return p
}

// ValidateRetryPolicy rejects values outside the ranges the UI and the docs promise.
func ValidateRetryPolicy(p RetryPolicy) error {
	if p.MaxAttempts < MinAttempts || p.MaxAttempts > MaxAttempts {
		return fmt.Errorf("max_attempts must be between %d and %d", MinAttempts, MaxAttempts)
	}
	if p.RequestTimeoutSeconds < MinTimeoutSeconds || p.RequestTimeoutSeconds > MaxTimeoutSeconds {
		return fmt.Errorf("request_timeout_seconds must be between %d and %d", MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	switch p.Backoff {
	case BackoffFixed, BackoffLinear, BackoffExponential:
	default:
		return fmt.Errorf("backoff must be one of %s, %s, %s", BackoffFixed, BackoffLinear, BackoffExponential)
	}
	return nil
}

// Timeout is the per-attempt HTTP timeout.
func (p RetryPolicy) Timeout() time.Duration {
	if p.RequestTimeoutSeconds <= 0 {
		return DefaultTimeoutSeconds * time.Second
	}
	return time.Duration(p.RequestTimeoutSeconds) * time.Second
}

// NextRetryAt reports when attempt+1 should run. The second return value is false
// when no retry is allowed: retries disabled, or the attempt budget is spent.
func (p RetryPolicy) NextRetryAt(attempt int) (time.Time, bool) {
	if p.Disabled || p.MaxAttempts <= 0 || attempt >= p.MaxAttempts {
		return time.Time{}, false
	}
	return time.Now().UTC().Add(p.delay(attempt)), true
}

// delay returns the pause after the given attempt number (1-based).
func (p RetryPolicy) delay(attempt int) time.Duration {
	switch p.Backoff {
	case BackoffFixed:
		return fixedRetryDelay
	case BackoffLinear:
		return time.Duration(attempt) * linearRetryStep
	default:
		delay := time.Duration(math.Pow(secondsPerAttemptPower, float64(attempt))) * time.Second
		if delay > maxRetryDelay {
			return maxRetryDelay
		}
		return delay
	}
}

// endpointPolicy reads the policy stored on an endpoint.
func endpointPolicy(ep models.WebhookEndpoint) RetryPolicy {
	return RetryPolicy{
		MaxAttempts:           ep.MaxAttempts,
		RequestTimeoutSeconds: ep.RequestTimeoutSeconds,
		Backoff:               ep.Backoff,
		Disabled:              ep.RetryDisabled,
	}.WithDefaults()
}

// applyRetryPolicy schedules the next attempt or marks the delivery as dead-letter.
func applyRetryPolicy(d *models.WebhookDelivery, p RetryPolicy) {
	if next, allowed := p.NextRetryAt(d.Attempt); allowed {
		d.NextRetryAt = &next
		return
	}
	d.NextRetryAt = nil
	d.DeadLetter = true
}
