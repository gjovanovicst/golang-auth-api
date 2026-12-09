-- Migration: 20261210_add_webhook_retry_policy
-- Description: Per-endpoint retry policy and dead-letter tracking.
--              max_attempts (1-10), request_timeout_seconds (1-60), backoff curve
--              (fixed|linear|exponential) and retry_disabled live on the endpoint;
--              webhook_deliveries.dead_letter marks attempts that will not be retried.
--              Defaults reproduce the previous behaviour: 5 attempts, 10 s timeout,
--              exponential backoff.

ALTER TABLE webhook_endpoints
    ADD COLUMN IF NOT EXISTS max_attempts            SMALLINT    NOT NULL DEFAULT 5,
    ADD COLUMN IF NOT EXISTS request_timeout_seconds SMALLINT    NOT NULL DEFAULT 10,
    ADD COLUMN IF NOT EXISTS backoff                 VARCHAR(20) NOT NULL DEFAULT 'exponential',
    ADD COLUMN IF NOT EXISTS retry_disabled          BOOLEAN     NOT NULL DEFAULT false;

ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS dead_letter BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE webhook_endpoints
    DROP CONSTRAINT IF EXISTS webhook_endpoints_max_attempts_check,
    DROP CONSTRAINT IF EXISTS webhook_endpoints_request_timeout_seconds_check,
    DROP CONSTRAINT IF EXISTS webhook_endpoints_backoff_check;

ALTER TABLE webhook_endpoints
    ADD CONSTRAINT webhook_endpoints_max_attempts_check CHECK (max_attempts BETWEEN 1 AND 10),
    ADD CONSTRAINT webhook_endpoints_request_timeout_seconds_check CHECK (request_timeout_seconds BETWEEN 1 AND 60),
    ADD CONSTRAINT webhook_endpoints_backoff_check CHECK (backoff IN ('fixed', 'linear', 'exponential'));
