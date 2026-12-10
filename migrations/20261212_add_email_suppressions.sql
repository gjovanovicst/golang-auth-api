-- Migration: 20261212_add_email_suppressions
-- Description: Per-application suppression list for addresses that must not receive
--              mail (hard bounces, complaints, manual blocks). The API checks it before
--              the SMTP call. A soft bounce can carry an expiry; hard bounces and
--              complaints are permanent and leave expires_at NULL.

CREATE TABLE IF NOT EXISTS email_suppressions (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id     UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    email      VARCHAR(255) NOT NULL,
    reason     VARCHAR(20) NOT NULL,
    source     VARCHAR(60) NOT NULL DEFAULT 'manual',
    note       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT email_suppressions_reason_check
        CHECK (reason IN ('hard_bounce', 'soft_bounce', 'complaint', 'manual'))
);

-- One row per (app, address); the address is stored lower-cased by the API.
CREATE UNIQUE INDEX IF NOT EXISTS idx_suppression_app_email
    ON email_suppressions (app_id, email);

-- The suppression check runs on every send and only cares about live rows.
CREATE INDEX IF NOT EXISTS idx_suppression_app_expires
    ON email_suppressions (app_id, expires_at);
