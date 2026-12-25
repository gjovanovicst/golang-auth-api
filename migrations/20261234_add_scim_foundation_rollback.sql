-- Rollback for 20261234_add_scim_foundation.sql.
-- Removes SCIM tokens and externalId mappings. Users, teams, memberships and role grants
-- are untouched; deprovisioned SCIM users remain as ordinary organisation users.

BEGIN;

DROP INDEX IF EXISTS idx_teams_org_scim_external;
DROP INDEX IF EXISTS idx_users_org_scim_external;

ALTER TABLE teams DROP COLUMN IF EXISTS scim_external_id;
ALTER TABLE users DROP COLUMN IF EXISTS scim_external_id;

DROP INDEX IF EXISTS idx_scim_tokens_organization_id;
DROP TABLE IF EXISTS scim_tokens;

COMMIT;
