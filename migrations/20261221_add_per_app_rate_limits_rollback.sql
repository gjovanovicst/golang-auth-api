-- Rollback for 20261221_add_per_app_rate_limits.sql.
-- Dropping the columns discards the overrides; every limiter falls back to its
-- compiled-in default. The API keeps working because NULL and "column missing" are
-- treated the same by the resolver.

ALTER TABLE applications
    DROP COLUMN IF EXISTS rl_login_per_min,
    DROP COLUMN IF EXISTS rl_register_per_min,
    DROP COLUMN IF EXISTS rl_2fa_per_min,
    DROP COLUMN IF EXISTS rl_api_per_min;
