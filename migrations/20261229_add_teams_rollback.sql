-- Rollback for 20261229_add_teams.sql.
-- Removes teams, memberships and team role grants. User and application data are
-- untouched; role assignments inherited through teams disappear.

BEGIN;

DROP TABLE IF EXISTS team_roles;
DROP TABLE IF EXISTS team_members;
DROP TABLE IF EXISTS teams;

COMMIT;
