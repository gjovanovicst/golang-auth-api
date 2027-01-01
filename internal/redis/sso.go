package redis

import (
	"errors"
	"time"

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

func popSSOValue(key string) (string, error) {
	if Rdb == nil {
		return "", errors.New("redis is not connected")
	}
	value, err := popValueScript.Run(ctx, Rdb, []string{key}).Text()
	if errors.Is(err, goredis.Nil) {
		return "", nil
	}
	return value, err
}

// SetSSOLoginState stores a browser-bound enterprise SSO login transaction.
func SetSSOLoginState(nonce, payload string, ttl time.Duration) error {
	if Rdb == nil {
		return errors.New("redis is not connected")
	}
	return Rdb.Set(ctx, "sso:login:"+nonce, payload, ttl).Err()
}

// ConsumeSSOLoginState atomically returns and deletes a login transaction.
func ConsumeSSOLoginState(nonce string) (string, error) {
	return popSSOValue("sso:login:" + nonce)
}

// SetSSOExchangeCode stores a short-lived one-time code for the frontend token exchange.
func SetSSOExchangeCode(code, payload string, ttl time.Duration) error {
	if Rdb == nil {
		return errors.New("redis is not connected")
	}
	return Rdb.Set(ctx, "sso:exchange:"+code, payload, ttl).Err()
}

// ConsumeSSOExchangeCode atomically returns and deletes an exchange code.
func ConsumeSSOExchangeCode(code string) (string, error) {
	return popSSOValue("sso:exchange:" + code)
}

// SetSAMLIdPLoginState stores a browser-bound SAML IdP login transaction.
func SetSAMLIdPLoginState(nonce, payload string, ttl time.Duration) error {
	if Rdb == nil {
		return errors.New("redis is not connected")
	}
	return Rdb.Set(ctx, "saml:idp:login:"+nonce, payload, ttl).Err()
}

// GetSAMLIdPLoginState reads a SAML IdP login transaction without consuming it.
func GetSAMLIdPLoginState(nonce string) (string, error) {
	if Rdb == nil {
		return "", errors.New("redis is not connected")
	}
	value, err := Rdb.Get(ctx, "saml:idp:login:"+nonce).Result()
	if errors.Is(err, goredis.Nil) {
		return "", nil
	}
	return value, err
}

// ConsumeSAMLIdPLoginState atomically returns and deletes a SAML IdP login transaction.
func ConsumeSAMLIdPLoginState(nonce string) (string, error) {
	return popSSOValue("saml:idp:login:" + nonce)
}

// ClaimSAMLAssertion records a SAML assertion ID for the assertion lifetime. It returns
// false when the ID was already recorded (replay).
func ClaimSAMLAssertion(assertionID string, ttl time.Duration) (bool, error) {
	if Rdb == nil {
		return false, errors.New("redis is not connected")
	}
	if ttl <= 0 {
		return false, errors.New("SAML assertion has no remaining lifetime")
	}
	return Rdb.SetNX(ctx, "saml:assertion:"+assertionID, "1", ttl).Result()
}
