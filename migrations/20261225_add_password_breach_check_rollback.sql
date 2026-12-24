-- Rollback for 20261225_add_password_breach_check.sql.
-- Dropping the columns turns the check off for every application (the default).

ALTER TABLE applications
    DROP COLUMN IF EXISTS pw_breach_check_enabled,
    DROP COLUMN IF EXISTS pw_breach_min_count;
