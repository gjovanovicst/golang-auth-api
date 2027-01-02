package redis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	goredis "github.com/go-redis/redis/v8"
)

// StateRetryAfterSeconds is the Retry-After value sent with 503 responses caused by an
// unavailable shared state store.
const StateRetryAfterSeconds = "5"

// sharedStateTimeout bounds one shared-state operation, retries included, so an
// unresponsive Redis fails a sign-in quickly instead of holding the request.
const sharedStateTimeout = 3 * time.Second

// ErrStateUnavailable reports that Redis could not answer for security-sensitive shared
// state (SSO/SAML and social login state, exchange codes, replay records, admin sessions
// and step-up markers). Callers must fail closed with a retryable error and must never fall back to
// process-local storage: another API instance could then accept the same message again.
var ErrStateUnavailable = errors.New("shared state store is unavailable")

var errNotConnected = errors.New("redis is not connected")

// StateError is the error returned for a failed shared-state operation. Its message names
// only the store, operation and failure class, so it is safe to log: keys, payloads and
// the Redis address are never included.
type StateError struct {
	Store     string
	Operation string
	Class     string
	cause     error
}

func (e *StateError) Error() string {
	return fmt.Sprintf("%s: store=%s operation=%s class=%s", ErrStateUnavailable, e.Store, e.Operation, e.Class)
}

// Is makes errors.Is(err, ErrStateUnavailable) match.
func (e *StateError) Is(target error) bool { return target == ErrStateUnavailable }

// Unwrap exposes the underlying Redis error to errors.Is/As.
func (e *StateError) Unwrap() error { return e.cause }

func stateErrorClass(err error) string {
	var netErr net.Error
	isNetErr := errors.As(err, &netErr)
	switch {
	case errors.Is(err, errNotConnected):
		return "not_connected"
	case errors.Is(err, context.DeadlineExceeded), isNetErr && netErr.Timeout():
		return "timeout"
	case isNetErr, errors.Is(err, io.EOF):
		return "connection"
	default:
		return "redis_error"
	}
}

// sharedState runs one shared-state operation with a bounded context. goredis.Nil is
// returned unchanged (the key does not exist); any other failure is counted, logged and
// returned as a *StateError.
func sharedState(store, operation string, run func(ctx context.Context, client *goredis.Client) error) error {
	err := errNotConnected
	if client := Rdb; client != nil {
		opCtx, cancel := context.WithTimeout(ctx, sharedStateTimeout)
		defer cancel()
		err = run(opCtx, client)
	}
	if err == nil || errors.Is(err, goredis.Nil) {
		return err
	}
	stateErr := &StateError{Store: store, Operation: operation, Class: stateErrorClass(err), cause: err}
	metrics.SharedStateErrorsTotal.WithLabelValues(store, operation).Inc()
	log.Printf("[shared-state] failing closed: store=%s operation=%s class=%s", store, operation, stateErr.Class)
	return stateErr
}

func setSharedState(store, key, value string, ttl time.Duration) error {
	return sharedState(store, metrics.StateOperationSave, func(ctx context.Context, client *goredis.Client) error {
		return client.Set(ctx, key, value, ttl).Err()
	})
}

// getSharedState returns an empty string and a nil error for a missing or expired key.
func getSharedState(store, key string) (string, error) {
	var value string
	err := sharedState(store, metrics.StateOperationRead, func(ctx context.Context, client *goredis.Client) error {
		var getErr error
		value, getErr = client.Get(ctx, key).Result()
		return getErr
	})
	if errors.Is(err, goredis.Nil) {
		return "", nil
	}
	return value, err
}

func deleteSharedState(store, key string) error {
	return sharedState(store, metrics.StateOperationDelete, func(ctx context.Context, client *goredis.Client) error {
		return client.Del(ctx, key).Err()
	})
}

// popSharedState atomically returns and deletes a key. A missing key (expired or already
// consumed, possibly by another instance) returns an empty string and a nil error.
func popSharedState(store, key string) (string, error) {
	var value string
	err := sharedState(store, metrics.StateOperationConsume, func(ctx context.Context, client *goredis.Client) error {
		var popErr error
		value, popErr = popValueScript.Run(ctx, client, []string{key}).Text()
		return popErr
	})
	if errors.Is(err, goredis.Nil) {
		metrics.SharedStateRejectionsTotal.WithLabelValues(store, metrics.StateRejectionMissing).Inc()
		return "", nil
	}
	return value, err
}

// claimSharedState records a key for ttl and reports false when it was already recorded.
func claimSharedState(store, key string, ttl time.Duration) (bool, error) {
	var claimed bool
	err := sharedState(store, metrics.StateOperationClaim, func(ctx context.Context, client *goredis.Client) error {
		var claimErr error
		claimed, claimErr = client.SetNX(ctx, key, "1", ttl).Result()
		return claimErr
	})
	if err != nil {
		return false, err
	}
	if !claimed {
		metrics.SharedStateRejectionsTotal.WithLabelValues(store, metrics.StateRejectionReplayed).Inc()
	}
	return claimed, nil
}
