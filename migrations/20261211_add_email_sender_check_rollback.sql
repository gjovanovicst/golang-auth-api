-- Rollback: 20261211_add_email_sender_check
-- Description: Remove the persisted sender verification report from SMTP configs.
--              The checks are read-only DNS lookups, so nothing else depends on the
--              columns; the GUI simply shows "never checked" again.

ALTER TABLE email_server_configs
    DROP CONSTRAINT IF EXISTS email_server_configs_sender_check_status_check;

ALTER TABLE email_server_configs
    DROP COLUMN IF EXISTS sender_check_status,
    DROP COLUMN IF EXISTS sender_check_report,
    DROP COLUMN IF EXISTS sender_checked_at;
