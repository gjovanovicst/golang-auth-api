-- v2.0 tenancy: organisation-level teams and their application role grants.
-- Additive: no existing data is changed. team_members.user_id references the existing
-- user rows; the org-level identity migration preserves canonical ids and remaps merged
-- aliases. A team's roles on applications are inherited by its members.
-- The migration is transactional and has a rollback script.

BEGIN;

CREATE TABLE IF NOT EXISTS teams (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_teams_org_name ON teams (organization_id, name);
CREATE INDEX IF NOT EXISTS idx_teams_organization_id ON teams (organization_id);

CREATE TABLE IF NOT EXISTS team_members (
    team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    added_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (team_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_team_members_user_id ON team_members (user_id);

CREATE TABLE IF NOT EXISTS team_roles (
    team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    app_id UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (team_id, app_id, role_id)
);

CREATE INDEX IF NOT EXISTS idx_team_roles_app_id ON team_roles (app_id);
CREATE INDEX IF NOT EXISTS idx_team_roles_role_id ON team_roles (role_id);

COMMIT;
