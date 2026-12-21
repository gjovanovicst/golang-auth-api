// Package ratelimit resolves per-application rate-limit overrides for the middleware.
//
// The policy is cached in Redis for a few minutes so a guarded request does not hit
// PostgreSQL; saving an application invalidates the entry (Invalidate), so a change
// applies to the next request. Redis is optional: without it the resolver reads the
// database on every request, and without an application row it returns the defaults.
package ratelimit

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	cacheTTL       = 5 * time.Minute
	redisOpTimeout = 200 * time.Millisecond
)

// Policy holds the per-minute limits for one application. Zero means "no override".
type Policy struct {
	LoginPerMin    int `json:"login_per_min"`
	RegisterPerMin int `json:"register_per_min"`
	TwoFAPerMin    int `json:"twofa_per_min"`
	APIPerMin      int `json:"api_per_min"`
}

// ForClass returns the override for a limiter class, or 0 for the default.
func (p Policy) ForClass(class string) int {
	switch class {
	case "login":
		return p.LoginPerMin
	case "register":
		return p.RegisterPerMin
	case "2fa":
		return p.TwoFAPerMin
	case "api":
		return p.APIPerMin
	default:
		return 0
	}
}

func cacheKey(appID uuid.UUID) string {
	return "ratelimit:policy:" + appID.String()
}

type resolver struct {
	db *gorm.DB
}

// NewResolver builds the function the middleware calls for every guarded request. The
// return type is deliberately unnamed so the middleware package can accept it without
// importing this package (which would create a cycle: middleware already imports admin,
// and admin invalidates the cache on save).
func NewResolver(db *gorm.DB) func(uuid.UUID, string) int {
	r := &resolver{db: db}
	return r.override
}

func (r *resolver) override(appID uuid.UUID, class string) int {
	policy, err := r.load(appID)
	if err != nil {
		log.Printf("[ratelimit] failed to resolve policy for app %s: %v (using defaults)", appID, err)
		return 0
	}
	return policy.ForClass(class)
}

func (r *resolver) load(appID uuid.UUID) (Policy, error) {
	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	if redis.Rdb != nil {
		if raw, err := redis.Rdb.Get(ctx, cacheKey(appID)).Result(); err == nil {
			var cached Policy
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached, nil
			}
		}
	}

	var app models.Application
	err := r.db.
		Select("rl_login_per_min", "rl_register_per_min", "rl_2fa_per_min", "rl_api_per_min").
		Where("id = ?", appID).
		Take(&app).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Policy{}, nil
		}
		return Policy{}, err
	}

	policy := Policy{
		LoginPerMin:    intValue(app.RLLoginPerMin),
		RegisterPerMin: intValue(app.RLRegisterPerMin),
		TwoFAPerMin:    intValue(app.RL2FAPerMin),
		APIPerMin:      intValue(app.RLAPIPerMin),
	}

	if redis.Rdb != nil {
		if payload, marshalErr := json.Marshal(policy); marshalErr == nil {
			_ = redis.Rdb.Set(ctx, cacheKey(appID), payload, cacheTTL).Err()
		}
	}

	return policy, nil
}

func intValue(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// Invalidate drops the cached policy for an application. Call it after saving the
// application; the next guarded request reads the new values.
func Invalidate(appID uuid.UUID) {
	if redis.Rdb == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), redisOpTimeout)
	defer cancel()

	if err := redis.Rdb.Del(ctx, cacheKey(appID)).Err(); err != nil {
		log.Printf("[ratelimit] failed to invalidate policy for app %s: %v", appID, err)
	}
}
