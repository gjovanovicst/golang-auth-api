package orgsso

import (
	"errors"
	"time"

	"github.com/crewjam/saml"
	redisstore "github.com/gjovanovicst/auth_api/internal/redis"
)

// RedisSAMLReplayCache records accepted SAML assertion IDs in Redis so replays across API
// instances fail closed.
type RedisSAMLReplayCache struct{}

// NewRedisSAMLReplayCache creates the production assertion replay cache.
func NewRedisSAMLReplayCache() *RedisSAMLReplayCache { return &RedisSAMLReplayCache{} }

func (RedisSAMLReplayCache) Consume(assertionID string, expiresAt time.Time) error {
	if assertionID == "" {
		return errors.New("SAML assertion ID is empty")
	}
	ttl := time.Until(expiresAt)
	if ttl <= 0 {
		return errors.New("SAML assertion is already expired")
	}
	claimed, err := redisstore.ClaimSAMLAssertion(assertionID, ttl)
	if err != nil {
		return err
	}
	if !claimed {
		return saml.ErrAssertionReplayed
	}
	return nil
}
