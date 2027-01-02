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

	// Shared security state kept in Redis (SSO/SAML and social login state, replay
	// records, admin markers).
	StateStoreSSOLogin           = "sso_login"
	StateStoreSSOExchange        = "sso_exchange"
	StateStoreSocialLogin        = "social_login"
	StateStoreSAMLIdPLogin       = "saml_idp_login"
	StateStoreSAMLReplay         = "saml_replay"
	StateStoreAdminSession       = "admin_session"
	StateStoreAdminStepUp        = "admin_step_up"
	StateStoreAdminStepUpPending = "admin_step_up_pending"

	StateOperationSave    = "save"
	StateOperationRead    = "read"
	StateOperationConsume = "consume"
	StateOperationClaim   = "claim"
	StateOperationDelete  = "delete"

	// StateRejectionMissing is state that expired or was already consumed;
	// StateRejectionReplayed is a SAML message ID that was already recorded.
	StateRejectionMissing  = "missing"
	StateRejectionReplayed = "replayed"
)

var (
	// WebhookPendingRetries is the number of delivery attempts whose next retry is due
	// or scheduled. Sampled by the retry worker at startup and every 30 seconds.
	WebhookPendingRetries = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "webhook_pending_retries",
		Help: "Webhook delivery attempts waiting for a retry (next_retry_at IS NOT NULL, success = false, dead_letter = false).",
	})

	// WebhookRetryClaimsTotal counts due retry rows claimed by workers.
	WebhookRetryClaimsTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "webhook_retry_claims_total",
		Help: "Webhook retry rows newly leased by workers.",
	})

	// WebhookRetryClaimContentionTotal counts worker ticks where due retries existed but
	// fewer rows were claimed than the due backlog (and the batch limit was not reached).
	WebhookRetryClaimContentionTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "webhook_retry_claim_contention_total",
		Help: "Retry worker ticks with unclaimed due rows despite staying below the batch limit.",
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

	// RateLimitRedisErrorsTotal counts Redis errors seen by rate-limit middleware.
	RateLimitRedisErrorsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "rate_limit_redis_errors_total",
		Help: "Redis errors encountered by rate-limit middleware, by limiter key prefix.",
	}, []string{"limiter"})

	// RateLimitFallbacksTotal counts requests that used the process-local fallback store.
	RateLimitFallbacksTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "rate_limit_fallbacks_total",
		Help: "Rate-limit checks served by the process-local fallback because Redis errored, by limiter.",
	}, []string{"limiter"})

	// RateLimitFailClosedRejectionsTotal counts requests rejected while Redis was unavailable
	// under the fail_closed policy.
	RateLimitFailClosedRejectionsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "rate_limit_fail_closed_rejections_total",
		Help: "Requests rejected because Redis was unavailable under the fail_closed policy, by limiter.",
	}, []string{"limiter"})

	// DBPoolBackpressureRejectionsTotal counts requests rejected by the optional DB pool guard.
	DBPoolBackpressureRejectionsTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "db_pool_backpressure_rejections_total",
		Help: "Requests rejected with 503 because the database connection pool reached its configured backpressure threshold.",
	})

	// SharedStateErrorsTotal counts failed Redis operations on shared security state. Each
	// one failed closed; there is no process-local fallback.
	SharedStateErrorsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "shared_state_errors_total",
		Help: "Redis failures on SSO/SAML and social login state, replay records and admin session/step-up markers (all fail closed), by store and operation.",
	}, []string{"store", "operation"})

	// SharedStateRejectionsTotal counts one-time state that was refused.
	SharedStateRejectionsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "shared_state_rejections_total",
		Help: "One-time SSO/SAML or social login state refused, by store and reason: missing (expired or already consumed), replayed.",
	}, []string{"store", "reason"})
)

// Register adds every collector to the given registry.
func Register(reg prometheus.Registerer) {
	reg.MustRegister(
		WebhookPendingRetries,
		WebhookRetryClaimsTotal,
		WebhookRetryClaimContentionTotal,
		WebhookDeadLettersTotal,
		WebhookDeliveryAttemptsTotal,
		WebhookDeliveryLatencySeconds,
		EmailSuppressedSendsTotal,
		EmailSendFailuresTotal,
		RateLimitRejectionsTotal,
		RateLimitRedisErrorsTotal,
		RateLimitFallbacksTotal,
		RateLimitFailClosedRejectionsTotal,
		DBPoolBackpressureRejectionsTotal,
		SharedStateErrorsTotal,
		SharedStateRejectionsTotal,
	)
}
