-- Rollback for 20261226_add_email_dsn_reader.sql.
-- Removing the columns turns the DSN/ARF mailbox reader off for every application; the
-- inbox itself is never modified by the migration.

ALTER TABLE applications
    DROP COLUMN IF EXISTS email_dsn_enabled,
    DROP COLUMN IF EXISTS email_dsn_host,
    DROP COLUMN IF EXISTS email_dsn_port,
    DROP COLUMN IF EXISTS email_dsn_username,
    DROP COLUMN IF EXISTS email_dsn_password_enc,
    DROP COLUMN IF EXISTS email_dsn_password_key_version,
    DROP COLUMN IF EXISTS email_dsn_maildir_path;
