package redis_test

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	goredis "github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

const secretKey = "secret-nonce-value"

type stateOperation struct {
	store, operation string
	run              func() error
}

func stateOperations() []stateOperation {
	discard := func(_ string, err error) error { return err }
	return []stateOperation{
		{"sso_login", "save", func() error { return redis.SetSSOLoginState(secretKey, "payload", time.Minute) }},
		{"sso_login", "consume", func() error { return discard(redis.ConsumeSSOLoginState(secretKey)) }},
		{"sso_exchange", "save", func() error { return redis.SetSSOExchangeCode(secretKey, "payload", time.Minute) }},
		{"sso_exchange", "consume", func() error { return discard(redis.ConsumeSSOExchangeCode(secretKey)) }},
		{"saml_idp_login", "save", func() error { return redis.SetSAMLIdPLoginState(secretKey, "payload", time.Minute) }},
		{"saml_idp_login", "read", func() error { return discard(redis.GetSAMLIdPLoginState(secretKey)) }},
		{"saml_idp_login", "consume", func() error { return discard(redis.ConsumeSAMLIdPLoginState(secretKey)) }},
		{"saml_replay", "claim", func() error {
			claimed, err := redis.ClaimSAMLAssertion(secretKey, time.Minute)
			if claimed {
				return errors.New("claim succeeded during an outage")
			}
			return err
		}},
		{"admin_session", "save", func() error { return redis.SetAdminSession(secretKey, "admin", time.Minute) }},
		{"admin_session", "read", func() error { return discard(redis.GetAdminSession(secretKey)) }},
		{"admin_step_up", "save", func() error { return redis.SetAdminStepUp(secretKey, "admin", time.Minute) }},
		{"admin_step_up", "read", func() error { return discard(redis.GetAdminStepUp(secretKey)) }},
		{"admin_step_up", "delete", func() error { return redis.DeleteAdminStepUp(secretKey) }},
		{"admin_step_up_pending", "save", func() error { return redis.SetAdminStepUpPending(secretKey, "payload", time.Minute) }},
		{"admin_step_up_pending", "read", func() error { return discard(redis.GetAdminStepUpPending(secretKey)) }},
		{"admin_step_up_pending", "delete", func() error { return redis.DeleteAdminStepUpPending(secretKey) }},
	}
}

func counterValue(t *testing.T, counter prometheus.Counter) float64 {
	t.Helper()
	var metric dto.Metric
	if err := counter.Write(&metric); err != nil {
		t.Fatal(err)
	}
	return metric.GetCounter().GetValue()
}

func assertOperationsFailClosed(t *testing.T) {
	t.Helper()
	for _, op := range stateOperations() {
		t.Run(op.store+"/"+op.operation, func(t *testing.T) {
			counter := metrics.SharedStateErrorsTotal.WithLabelValues(op.store, op.operation)
			before := counterValue(t, counter)
			err := op.run()
			if !errors.Is(err, redis.ErrStateUnavailable) {
				t.Fatalf("err=%v, want ErrStateUnavailable", err)
			}
			if strings.Contains(err.Error(), secretKey) || strings.Contains(err.Error(), "127.0.0.1") {
				t.Fatalf("error exposes a key or address: %v", err)
			}
			if got := counterValue(t, counter); got != before+1 {
				t.Fatalf("error counter=%v, want %v", got, before+1)
			}
		})
	}
}

func TestSharedStateFailsClosedDuringOutage(t *testing.T) {
	redistest.Break(t)
	assertOperationsFailClosed(t)
}

func TestSharedStateFailsClosedWithoutClient(t *testing.T) {
	previous := redis.Rdb
	redis.Rdb = nil
	t.Cleanup(func() { redis.Rdb = previous })
	assertOperationsFailClosed(t)
}

func TestMissingStateIsNotAnOutage(t *testing.T) {
	redistest.Connect(t)
	missing := metrics.SharedStateRejectionsTotal.WithLabelValues("sso_login", "missing")
	before := counterValue(t, missing)
	if value, err := redis.ConsumeSSOLoginState(uuid.NewString()); err != nil || value != "" {
		t.Fatalf("missing login state=(%q,%v)", value, err)
	}
	if got := counterValue(t, missing); got != before+1 {
		t.Fatalf("missing counter=%v, want %v", got, before+1)
	}
	if _, err := redis.GetAdminSession(uuid.NewString()); !errors.Is(err, goredis.Nil) || errors.Is(err, redis.ErrStateUnavailable) {
		t.Fatalf("missing admin session err=%v, want redis.Nil", err)
	}
}

// Concurrent consumers stand in for API instances racing on the same message.
func TestOneTimeStateHasOneWinnerAcrossInstances(t *testing.T) {
	redistest.Connect(t)
	race := func(attempt func() (bool, error)) int32 {
		var winners int32
		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				won, err := attempt()
				if err != nil {
					t.Errorf("attempt: %v", err)
				}
				if won {
					atomic.AddInt32(&winners, 1)
				}
			}()
		}
		wg.Wait()
		return winners
	}

	code := uuid.NewString()
	if err := redis.SetSSOExchangeCode(code, "payload", time.Minute); err != nil {
		t.Fatal(err)
	}
	if winners := race(func() (bool, error) {
		value, err := redis.ConsumeSSOExchangeCode(code)
		return value != "", err
	}); winners != 1 {
		t.Fatalf("exchange code winners=%d, want 1", winners)
	}

	replayed := metrics.SharedStateRejectionsTotal.WithLabelValues("saml_replay", "replayed")
	before := counterValue(t, replayed)
	assertionID := uuid.NewString()
	if winners := race(func() (bool, error) { return redis.ClaimSAMLAssertion(assertionID, time.Minute) }); winners != 1 {
		t.Fatalf("assertion claim winners=%d, want 1", winners)
	}
	if got := counterValue(t, replayed); got != before+19 {
		t.Fatalf("replayed counter=%v, want %v", got, before+19)
	}
}
