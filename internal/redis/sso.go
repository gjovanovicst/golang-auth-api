package redis

import (
	"errors"
	"time"

	"github.com/gjovanovicst/auth_api/internal/metrics"
	goredis "github.com/go-redis/redis/v8"
)

// popValueScript returns and deletes a key atomically so short-lived SSO login/exchange
// codes are strictly single-use even when multiple API instances race.
var popValueScript = goredis.NewScript(`
local value = redis.call("GET", KEYS[1])
if not value then
  return nil
end
redis.call("DEL", KEYS[1])
return value
`)

// SetSSOLoginState stores a browser-bound enterprise SSO login transaction.
func SetSSOLoginState(nonce, payload string, ttl time.Duration) error {
	return setSharedState(metrics.StateStoreSSOLogin, "sso:login:"+nonce, payload, ttl)
}

// ConsumeSSOLoginState atomically returns and deletes a login transaction.
func ConsumeSSOLoginState(nonce string) (string, error) {
	return popSharedState(metrics.StateStoreSSOLogin, "sso:login:"+nonce)
}

// SetSSOExchangeCode stores a short-lived one-time code for the frontend token exchange.
func SetSSOExchangeCode(code, payload string, ttl time.Duration) error {
	return setSharedState(metrics.StateStoreSSOExchange, "sso:exchange:"+code, payload, ttl)
}

// ConsumeSSOExchangeCode atomically returns and deletes an exchange code.
func ConsumeSSOExchangeCode(code string) (string, error) {
	return popSharedState(metrics.StateStoreSSOExchange, "sso:exchange:"+code)
}

// SetSocialLoginState records the nonce of a social login or account-linking state.
func SetSocialLoginState(nonce string, ttl time.Duration) error {
	return setSharedState(metrics.StateStoreSocialLogin, "oauth:state:"+nonce, "1", ttl)
}

// ConsumeSocialLoginState atomically redeems a social login nonce. It returns false when
// the nonce was never issued, expired or was already used.
func ConsumeSocialLoginState(nonce string) (bool, error) {
	value, err := popSharedState(metrics.StateStoreSocialLogin, "oauth:state:"+nonce)
	return value != "", err
}

// SetSAMLIdPLoginState stores a browser-bound SAML IdP login transaction.
func SetSAMLIdPLoginState(nonce, payload string, ttl time.Duration) error {
	return setSharedState(metrics.StateStoreSAMLIdPLogin, "saml:idp:login:"+nonce, payload, ttl)
}

// GetSAMLIdPLoginState reads a SAML IdP login transaction without consuming it.
func GetSAMLIdPLoginState(nonce string) (string, error) {
	return getSharedState(metrics.StateStoreSAMLIdPLogin, "saml:idp:login:"+nonce)
}

// ConsumeSAMLIdPLoginState atomically returns and deletes a SAML IdP login transaction.
func ConsumeSAMLIdPLoginState(nonce string) (string, error) {
	return popSharedState(metrics.StateStoreSAMLIdPLogin, "saml:idp:login:"+nonce)
}

// ClaimSAMLAssertion records a SAML assertion ID for the assertion lifetime. It returns
// false when the ID was already recorded (replay).
func ClaimSAMLAssertion(assertionID string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, errors.New("SAML assertion has no remaining lifetime")
	}
	return claimSharedState(metrics.StateStoreSAMLReplay, "saml:assertion:"+assertionID, ttl)
}
