-- Rollback: 20261210_add_webhook_retry_policy
-- Description: Remove the per-endpoint retry policy and the dead-letter flag.
--              Endpoints fall back to the built-in defaults after this runs, and the
--              delivery history loses the information about which attempts were
--              abandoned; export webhook_deliveries first if that matters.

ALTER TABLE webhook_endpoints
    DROP CONSTRAINT IF EXISTS webhook_endpoints_max_attempts_check,
    DROP CONSTRAINT IF EXISTS webhook_endpoints_request_timeout_seconds_check,
    DROP CONSTRAINT IF EXISTS webhook_endpoints_backoff_check;

ALTER TABLE webhook_endpoints
    DROP COLUMN IF EXISTS max_attempts,
    DROP COLUMN IF EXISTS request_timeout_seconds,
    DROP COLUMN IF EXISTS backoff,
    DROP COLUMN IF EXISTS retry_disabled;

ALTER TABLE webhook_deliveries
    DROP COLUMN IF EXISTS dead_letter;
