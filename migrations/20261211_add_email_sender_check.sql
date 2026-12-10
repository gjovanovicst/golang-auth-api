-- Migration: 20261211_add_email_sender_check
-- Description: Persist the last SPF/DKIM/DMARC report for an SMTP configuration's From
--              address, so the GUI can show the last result and refresh it at most once
--              per hour. Populated by the sender verification action; NULL until then.

ALTER TABLE email_server_configs
    ADD COLUMN IF NOT EXISTS sender_check_status VARCHAR(10),
    ADD COLUMN IF NOT EXISTS sender_check_report JSONB,
    ADD COLUMN IF NOT EXISTS sender_checked_at   TIMESTAMP WITH TIME ZONE;

ALTER TABLE email_server_configs
    DROP CONSTRAINT IF EXISTS email_server_configs_sender_check_status_check;

ALTER TABLE email_server_configs
    ADD CONSTRAINT email_server_configs_sender_check_status_check
        CHECK (sender_check_status IS NULL OR sender_check_status IN ('pass', 'warn', 'fail'));
