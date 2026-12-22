-- Rollback for 20261222_add_app_audit_retention.sql.
-- Dropping the column discards per-app overrides; those applications fall back to the
-- global preset or severity defaults. Existing expires_at values are left untouched.

ALTER TABLE applications
    DROP COLUMN IF EXISTS audit_retention_days;
