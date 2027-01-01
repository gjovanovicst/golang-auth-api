-- Rollback for 20261241_add_saml_idp_foundation.sql. Only the v2.6 SAML IdP foundation
-- objects are removed; applications, users, OIDC clients and existing SSO data remain.

BEGIN;

DROP TABLE IF EXISTS saml_service_providers;
DROP TABLE IF EXISTS saml_idp_configs;

COMMIT;
