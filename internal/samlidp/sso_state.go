package samlidp

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/crewjam/saml"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
)

const (
	samlLoginStateTTL   = 10 * time.Minute
	samlLoginCookieName = "saml_idp_login"
	maxSAMLRequestBytes = 2 << 20
)

// LoginTransaction is the server-side half of an SP-initiated SAML SSO request. The
// browser only carries an opaque nonce (in the login URL and an HttpOnly cookie); the
// original AuthnRequest binding, SP and RelayState stay in the shared state store.
type LoginTransaction struct {
	AppID      string            `json:"app_id"`
	SPEntityID string            `json:"sp_entity_id"`
	SPName     string            `json:"sp_name,omitempty"`
	RequestID  string            `json:"request_id"`
	RelayState string            `json:"relay_state,omitempty"`
	Method     string            `json:"method"`
	RawQuery   string            `json:"raw_query,omitempty"`
	PostForm   map[string]string `json:"post_form,omitempty"`
	ExpiresAt  time.Time         `json:"expires_at"`
}

// LoginStateStore persists SAML login transactions. RedisStateStore is the only non-test
// implementation; in-memory fakes live in _test.go files.
type LoginStateStore interface {
	SaveLogin(nonce, payload string, ttl time.Duration) error
	GetLogin(nonce string) (string, error)
	ConsumeLogin(nonce string) (string, error)
}

// RedisStateStore persists SAML IdP login transactions in Redis fail-closed.
type RedisStateStore struct{}

// NewRedisStateStore creates the production SAML IdP login state store.
func NewRedisStateStore() *RedisStateStore { return &RedisStateStore{} }

func (RedisStateStore) SaveLogin(nonce, payload string, ttl time.Duration) error {
	return redisstore.SetSAMLIdPLoginState(nonce, payload, ttl)
}

func (RedisStateStore) GetLogin(nonce string) (string, error) {
	return redisstore.GetSAMLIdPLoginState(nonce)
}

func (RedisStateStore) ConsumeLogin(nonce string) (string, error) {
	return redisstore.ConsumeSAMLIdPLoginState(nonce)
}

// RedisReplayCache records AuthnRequest, LogoutRequest and assertion IDs in the shared
// Redis store so replay protection works across API instances and fails closed when Redis
// is unavailable.
type RedisReplayCache struct{}

// NewRedisReplayCache creates the production SAML replay cache.
func NewRedisReplayCache() *RedisReplayCache { return &RedisReplayCache{} }

// Consume records a message ID for its lifetime and refuses an ID that was already recorded.
//
// The IDs live in their own namespace: when an application's SAML IdP is also registered as
// an organisation provider of this deployment, the service-provider side must still be able to
// accept the assertion once.
func (RedisReplayCache) Consume(key string, expiresAt time.Time) error {
	if key == "" {
		return errors.New("saml replay key is empty")
	}
	ttl := time.Until(expiresAt)
	if ttl <= 0 {
		return errors.New("saml message is already expired")
	}
	claimed, err := redisstore.ClaimSAMLAssertion("idp:"+key, ttl)
	if err != nil {
		return err
	}
	if !claimed {
		return saml.ErrAssertionReplayed
	}
	return nil
}

func randomSAMLToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
