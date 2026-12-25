-- Rollback for 20261232_add_activity_log_org.sql.
-- Removes the organisation scope from activity logs. Log rows and their app/user data are
-- untouched.

BEGIN;

DROP INDEX IF EXISTS idx_activity_logs_organization_id;

ALTER TABLE activity_logs
    DROP CONSTRAINT IF EXISTS fk_activity_logs_organization;

ALTER TABLE activity_logs
    DROP COLUMN IF EXISTS organization_id;

COMMIT;
