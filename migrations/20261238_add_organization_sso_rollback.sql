-- Rollback for 20261238_add_organization_sso.sql. Only the v2.1 federation objects are
-- removed; users, teams, applications and existing credentials are untouched.

BEGIN;

DROP TABLE IF EXISTS organization_sso_policies;
DROP TABLE IF EXISTS user_external_identities;
DROP TABLE IF EXISTS organization_sso_providers;
DROP TABLE IF EXISTS organization_domains;

COMMIT;
