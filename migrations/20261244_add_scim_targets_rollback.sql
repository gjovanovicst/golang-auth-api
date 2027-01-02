-- Rollback for 20261244_add_scim_targets.sql. Removes the configured targets and their
-- encrypted credentials. Organisations, applications, teams, users and inbound SCIM tokens
-- stay, and accounts at the external servers are not changed.

BEGIN;

DROP TABLE IF EXISTS scim_target_teams;
DROP TABLE IF EXISTS scim_targets;

COMMIT;
