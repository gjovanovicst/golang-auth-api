-- Self-hosted SMTP DSN/ARF mailbox reader (#72).
-- Per-application IMAP settings or a local Maildir path. The IMAP password is stored
-- encrypted at rest (AES-256-GCM with the webhook keyring; key version per row) because
-- the reader needs the plaintext to log in; the GUI never returns it.
-- Poll interval and mailbox are process-wide: EMAIL_DSN_POLL_INTERVAL_MINUTES /
-- EMAIL_DSN_MAILBOX.

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS email_dsn_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS email_dsn_host VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_dsn_port INTEGER NOT NULL DEFAULT 993
        CHECK (email_dsn_port >= 1 AND email_dsn_port <= 65535),
    ADD COLUMN IF NOT EXISTS email_dsn_username VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS email_dsn_password_enc BYTEA,
    ADD COLUMN IF NOT EXISTS email_dsn_password_key_version SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS email_dsn_maildir_path VARCHAR(500) NOT NULL DEFAULT '';

COMMENT ON COLUMN applications.email_dsn_password_enc IS 'IMAP password ciphertext (webhook keyring); never returned by the API';
