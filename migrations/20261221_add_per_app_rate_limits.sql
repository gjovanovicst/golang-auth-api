-- Per-application rate-limit policies (#54).
-- NULL means "use the compiled-in default". Values are requests per minute per client IP.
-- The upper bound is a sanity cap: an override is a policy decision, not a way to disable
-- rate limiting entirely.

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS rl_login_per_min INTEGER
        CHECK (rl_login_per_min IS NULL OR (rl_login_per_min >= 1 AND rl_login_per_min <= 10000)),
    ADD COLUMN IF NOT EXISTS rl_register_per_min INTEGER
        CHECK (rl_register_per_min IS NULL OR (rl_register_per_min >= 1 AND rl_register_per_min <= 10000)),
    ADD COLUMN IF NOT EXISTS rl_2fa_per_min INTEGER
        CHECK (rl_2fa_per_min IS NULL OR (rl_2fa_per_min >= 1 AND rl_2fa_per_min <= 10000)),
    ADD COLUMN IF NOT EXISTS rl_api_per_min INTEGER
        CHECK (rl_api_per_min IS NULL OR (rl_api_per_min >= 1 AND rl_api_per_min <= 10000));

COMMENT ON COLUMN applications.rl_login_per_min IS 'Per-app login rate limit, requests per minute per IP; NULL = default';
COMMENT ON COLUMN applications.rl_register_per_min IS 'Per-app registration rate limit, requests per minute per IP; NULL = default';
COMMENT ON COLUMN applications.rl_2fa_per_min IS 'Per-app 2FA rate limit, requests per minute per IP; NULL = default';
COMMENT ON COLUMN applications.rl_api_per_min IS 'Per-app rate limit for the remaining api:* limiters, requests per minute per IP; NULL = default';
