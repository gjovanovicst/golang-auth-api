-- Rollback for 20261228_add_admin_key_org_scope.sql.
-- Removes the admin-key organisation binding. Organisation-bound admin keys remain as
-- ordinary admin keys (global/super-admin) after the rollback, so revoke them first if
-- that is not intended. App keys are untouched.

BEGIN;

ALTER TABLE api_keys
    DROP CONSTRAINT IF EXISTS fk_api_keys_organization;

DROP INDEX IF EXISTS idx_api_keys_organization_id;

ALTER TABLE api_keys
    DROP COLUMN IF EXISTS organization_id;

COMMIT;
