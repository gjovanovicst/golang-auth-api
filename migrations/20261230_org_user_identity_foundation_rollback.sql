-- Rollback for 20261230_org_user_identity_foundation.sql.
-- Removes the org-identity foundation tables and users.organization_id. User rows and
-- their app_id/email data are untouched; application-scoped auth already works without
-- this foundation.

BEGIN;

DROP TABLE IF EXISTS user_aliases;
DROP TABLE IF EXISTS user_app_memberships;

DROP INDEX IF EXISTS idx_users_organization_email;
DROP INDEX IF EXISTS idx_users_organization_id;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS fk_users_organization;

ALTER TABLE users
    DROP COLUMN IF EXISTS organization_id;

COMMIT;
