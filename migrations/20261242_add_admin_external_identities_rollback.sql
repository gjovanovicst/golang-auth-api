-- Rollback for 20261242_add_admin_external_identities.sql. Removes only the admin GUI SSO
-- link table; admin accounts, organisation SSO providers and app-user federation data stay.

BEGIN;

DROP TABLE IF EXISTS admin_external_identities;

COMMIT;
