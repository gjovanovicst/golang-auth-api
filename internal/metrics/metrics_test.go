package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func gatherRegistry(t *testing.T) *prometheus.Registry {
	t.Helper()
	reg := prometheus.NewRegistry()
	Register(reg)
	return reg
}

// valueOf returns the counter or gauge value for a metric and label set, 0 when the
// series does not exist yet.
func valueOf(t *testing.T, reg *prometheus.Registry, name string, labels map[string]string) float64 {
	t.Helper()

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}

	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			if !labelsMatch(metric.GetLabel(), labels) {
				continue
			}
			if metric.Counter != nil {
				return metric.Counter.GetValue()
			}
			if metric.Gauge != nil {
				return metric.Gauge.GetValue()
			}
		}
	}
	return 0
}

func labelsMatch(pairs []*dto.LabelPair, want map[string]string) bool {
	if len(want) == 0 {
		return len(pairs) == 0
	}
	for _, pair := range pairs {
		if want[pair.GetName()] != pair.GetValue() {
			return false
		}
	}
	return true
}

func TestRegisterAddsEveryCollector(t *testing.T) {
	reg := gatherRegistry(t)

	// Label-vector collectors only appear in a gather once a series exists.
	WebhookPendingRetries.Set(0)
	WebhookRetryClaimsTotal.Inc()
	WebhookRetryClaimContentionTotal.Inc()
	WebhookDeadLettersTotal.WithLabelValues(DeadLetterExhausted)
	WebhookDeliveryAttemptsTotal.WithLabelValues(OutcomeSuccess)
	WebhookDeliveryLatencySeconds.WithLabelValues(OutcomeSuccess)
	EmailSuppressedSendsTotal.WithLabelValues("manual")
	EmailSendFailuresTotal.WithLabelValues(StageSend)
	RateLimitRejectionsTotal.WithLabelValues("api:login")
	RateLimitRedisErrorsTotal.WithLabelValues("api:login")
	RateLimitFallbacksTotal.WithLabelValues("api:login")
	RateLimitFailClosedRejectionsTotal.WithLabelValues("api:login")
	DBPoolBackpressureRejectionsTotal.Inc()
	SharedStateErrorsTotal.WithLabelValues(StateStoreSSOLogin, StateOperationConsume)
	SharedStateRejectionsTotal.WithLabelValues(StateStoreSAMLReplay, StateRejectionReplayed)

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}

	seen := make(map[string]bool, len(families))
	for _, family := range families {
		seen[family.GetName()] = true
	}

	for _, name := range []string{
		"webhook_pending_retries",
		"webhook_retry_claims_total",
		"webhook_retry_claim_contention_total",
		"webhook_dead_letters_total",
		"webhook_delivery_attempts_total",
		"webhook_delivery_latency_seconds",
		"email_suppressed_sends_total",
		"email_send_failures_total",
		"rate_limit_rejections_total",
		"rate_limit_redis_errors_total",
		"rate_limit_fallbacks_total",
		"rate_limit_fail_closed_rejections_total",
		"db_pool_backpressure_rejections_total",
		"shared_state_errors_total",
		"shared_state_rejections_total",
	} {
		if !seen[name] {
			t.Fatalf("metric %q was not registered", name)
		}
	}
}

func TestCountersAndGaugeIncrement(t *testing.T) {
	reg := gatherRegistry(t)

	before := valueOf(t, reg, "webhook_delivery_attempts_total", map[string]string{"outcome": OutcomeSuccess})
	WebhookDeliveryAttemptsTotal.WithLabelValues(OutcomeSuccess).Inc()
	if got := valueOf(t, reg, "webhook_delivery_attempts_total", map[string]string{"outcome": OutcomeSuccess}); got != before+1 {
		t.Fatalf("attempts counter: got %v, want %v", got, before+1)
	}

	WebhookPendingRetries.Set(3)
	if got := valueOf(t, reg, "webhook_pending_retries", nil); got != 3 {
		t.Fatalf("pending gauge: got %v", got)
	}

	deadBefore := valueOf(t, reg, "webhook_dead_letters_total", map[string]string{"reason": DeadLetterExhausted})
	WebhookDeadLettersTotal.WithLabelValues(DeadLetterExhausted).Inc()
	if got := valueOf(t, reg, "webhook_dead_letters_total", map[string]string{"reason": DeadLetterExhausted}); got != deadBefore+1 {
		t.Fatalf("dead letter counter: got %v", got)
	}

	limiterBefore := valueOf(t, reg, "rate_limit_rejections_total", map[string]string{"limiter": "api:login"})
	RateLimitRejectionsTotal.WithLabelValues("api:login").Inc()
	if got := valueOf(t, reg, "rate_limit_rejections_total", map[string]string{"limiter": "api:login"}); got != limiterBefore+1 {
		t.Fatalf("rate limit counter: got %v", got)
	}
}
