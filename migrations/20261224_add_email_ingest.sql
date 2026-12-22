-- Email bounce/complaint ingestion (#49).
-- Provider credentials and the soft-bounce policy live on the application; provider
-- secrets are stored only as hashes (Postmark token) or public keys (SendGrid).
-- email_bounce_events keeps every ingested event and dedupes webhook retries.

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS email_ingest_ses_topic_arn VARCHAR(512) DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_ingest_sendgrid_key TEXT DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_ingest_postmark_token_hash VARCHAR(255) DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_soft_bounce_threshold INTEGER DEFAULT 3,
    ADD COLUMN IF NOT EXISTS email_soft_bounce_window_hours INTEGER DEFAULT 24,
    ADD COLUMN IF NOT EXISTS email_soft_bounce_expiry_days INTEGER DEFAULT 30;

CREATE TABLE IF NOT EXISTS email_bounce_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id UUID NOT NULL,
    email VARCHAR(255) NOT NULL,
    provider VARCHAR(30) NOT NULL,
    event_key VARCHAR(255) NOT NULL,
    event_type VARCHAR(20) NOT NULL,
    message_id VARCHAR(255) NOT NULL DEFAULT '',
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_bounce_app_email_time ON email_bounce_events (app_id, email, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bounce_dedupe ON email_bounce_events (provider, event_key);
