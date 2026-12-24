-- Rollback for 20261227_add_organizations.sql (v2.0 tenancy, PR 1).
-- Removes the organisation layer and admin membership table. Organisations created after
-- the migration and any org-admin memberships are lost; tenant ids and application data
-- are untouched. Admin accounts keep running as global admins without the super flag.

BEGIN;

DROP TABLE IF EXISTS admin_org_memberships;

ALTER TABLE admin_accounts
    DROP COLUMN IF EXISTS is_super_admin;

ALTER TABLE tenants
    DROP CONSTRAINT IF EXISTS fk_tenants_organization;

DROP INDEX IF EXISTS idx_tenants_organization_id;

ALTER TABLE tenants
    DROP COLUMN IF EXISTS organization_id;

DROP TABLE IF EXISTS organizations;

COMMIT;
