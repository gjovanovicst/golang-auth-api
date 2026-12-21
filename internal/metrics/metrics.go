// Package metrics owns the Prometheus collectors for delivery and abuse signals. They
// live outside internal/health so that the webhook, email and rate-limit packages can
// record them without importing the HTTP handler.
//
// Cardinality rule: labels are fixed, small sets defined here. Never add app_id, user
// id, endpoint id or an email address — those grow without bound and would make the
// scrape expensive and the series impossible to aggregate. Per-application numbers stay
// in the database and in the admin GUI.
package metrics

import "github.com/prometheus/client_golang/prometheus"

// Label values. Keep these lists in sync with the code that records them.
const (
	// OutcomeSuccess / OutcomeHTTPError / OutcomeTransportError / OutcomeSignError.
	OutcomeSuccess        = "success"
	OutcomeHTTPError      = "http_error"
	OutcomeTransportError = "transport_error"
	OutcomeSignError      = "sign_error"

	// DeadLetterExhausted / DeadLetterDisabled / DeadLetterSignError.
	DeadLetterExhausted = "exhausted"
	DeadLetterDisabled  = "disabled"
	DeadLetterSignError = "sign_error"

	// Email failure stages.
	StageTemplate = "template"
	StageRender   = "render"
	StageSend     = "send"
)

var (
	// WebhookPendingRetries is the number of delivery attempts whose next retry is due
	// or scheduled. Sampled by the retry worker at startup and every 30 seconds.
	WebhookPendingRetries = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "webhook_pending_retries",
		Help: "Webhook delivery attempts waiting for a retry (next_retry_at IS NOT NULL and success = false).",
	})

	// WebhookDeadLettersTotal counts deliveries that will not be retried again, by reason.
	WebhookDeadLettersTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "webhook_dead_letters_total",
		Help: "Deliveries that will never be retried, by reason: exhausted, disabled, sign_error.",
	}, []string{"reason"})

	// WebhookDeliveryAttemptsTotal counts delivery attempts by outcome.
	WebhookDeliveryAttemptsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "webhook_delivery_attempts_total",
		Help: "Webhook delivery attempts by outcome: success, http_error, transport_error, sign_error.",
	}, []string{"outcome"})

	// WebhookDeliveryLatencySeconds observes HTTP delivery latency by outcome.
	WebhookDeliveryLatencySeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "webhook_delivery_latency_seconds",
		Help:    "Latency of webhook HTTP delivery attempts by outcome.",
		Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"outcome"})

	// EmailSuppressedSendsTotal counts sends skipped because the address is suppressed.
	EmailSuppressedSendsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "email_suppressed_sends_total",
		Help: "Emails not sent because the address is on the suppression list, by reason.",
	}, []string{"reason"})

	// EmailSendFailuresTotal counts failed sends by stage.
	EmailSendFailuresTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "email_send_failures_total",
		Help: "Email sends that failed, by stage: template, render, send.",
	}, []string{"stage"})

	// RateLimitRejectionsTotal counts requests rejected by the rate-limit middleware.
	RateLimitRejectionsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "rate_limit_rejections_total",
		Help: "Requests rejected by rate limiting or lockout, by limiter key prefix.",
	}, []string{"limiter"})
)

// Register adds every collector to the given registry.
func Register(reg prometheus.Registerer) {
	reg.MustRegister(
		WebhookPendingRetries,
		WebhookDeadLettersTotal,
		WebhookDeliveryAttemptsTotal,
		WebhookDeliveryLatencySeconds,
		EmailSuppressedSendsTotal,
		EmailSendFailuresTotal,
		RateLimitRejectionsTotal,
	)
}
