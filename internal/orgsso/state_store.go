package orgsso

import (
	"errors"
	"time"

	"github.com/crewjam/saml"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
)

// StateStore persists browser-bound SSO login transactions and one-time exchange codes.
// RedisStateStore is the only non-test implementation: process-local storage would let
// another API instance accept the same state again. In-memory fakes live in _test.go files.
type StateStore interface {
	SaveLogin(nonce, payload string, ttl time.Duration) error
	ConsumeLogin(nonce string) (string, error)
	SaveExchange(code, payload string, ttl time.Duration) error
	ConsumeExchange(code string) (string, error)
}

// IsStateUnavailable reports whether an SSO login failed because the shared Redis state
// store could not answer, rather than because the login itself was invalid. Callers must
// fail closed and tell the client to retry.
func IsStateUnavailable(err error) bool {
	if errors.Is(err, redisstore.ErrStateUnavailable) {
		return true
	}
	// The SAML library reports replay-cache failures in PrivateErr, which it does not unwrap.
	var invalid *saml.InvalidResponseError
	return errors.As(err, &invalid) && errors.Is(invalid.PrivateErr, redisstore.ErrStateUnavailable)
}

// samlResponseError hides the details of an invalid SAML response, but keeps a shared-state
// outage recognisable so that it is not reported as an invalid login.
func samlResponseError(err error) error {
	if IsStateUnavailable(err) {
		return redisstore.ErrStateUnavailable
	}
	return invalidf("SAML response validation failed")
}

// RedisStateStore stores login transactions and exchange codes in Redis.
type RedisStateStore struct{}

// NewRedisStateStore creates the production state store.
func NewRedisStateStore() *RedisStateStore { return &RedisStateStore{} }

func (s *RedisStateStore) SaveLogin(nonce, payload string, ttl time.Duration) error {
	return redisstore.SetSSOLoginState(nonce, payload, ttl)
}

func (s *RedisStateStore) ConsumeLogin(nonce string) (string, error) {
	return redisstore.ConsumeSSOLoginState(nonce)
}

func (s *RedisStateStore) SaveExchange(code, payload string, ttl time.Duration) error {
	return redisstore.SetSSOExchangeCode(code, payload, ttl)
}

func (s *RedisStateStore) ConsumeExchange(code string) (string, error) {
	return redisstore.ConsumeSSOExchangeCode(code)
}
