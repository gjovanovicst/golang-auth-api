-- Rollback for 20261243_add_org_sso_branding.sql. Removes only optional SSO branding;
-- organisations, domains, providers and policies stay.

BEGIN;

DROP TABLE IF EXISTS organization_sso_branding;

COMMIT;
