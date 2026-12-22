-- Rollback for 20261224_add_email_ingest.sql.
-- Drops the stored bounce events (soft-bounce counters included) and the per-app
-- ingestion settings. The suppression list itself is untouched.

DROP TABLE IF EXISTS email_bounce_events;

ALTER TABLE applications
    DROP COLUMN IF EXISTS email_ingest_ses_topic_arn,
    DROP COLUMN IF EXISTS email_ingest_sendgrid_key,
    DROP COLUMN IF EXISTS email_ingest_postmark_token_hash,
    DROP COLUMN IF EXISTS email_soft_bounce_threshold,
    DROP COLUMN IF EXISTS email_soft_bounce_window_hours,
    DROP COLUMN IF EXISTS email_soft_bounce_expiry_days;
