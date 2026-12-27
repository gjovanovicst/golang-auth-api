package orgsso

import (
	"time"

	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
)

// StateStore persists browser-bound SSO login transactions and one-time exchange codes.
// RedisStateStore is used in production; tests can supply an in-memory implementation.
type StateStore interface {
	SaveLogin(nonce, payload string, ttl time.Duration) error
	ConsumeLogin(nonce string) (string, error)
	SaveExchange(code, payload string, ttl time.Duration) error
	ConsumeExchange(code string) (string, error)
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
