-- v2.7 provisioning: outbound SCIM 2.0 targets and the teams each target receives.
-- Additive only: no existing table or row is changed, and nothing is sent until an
-- administrator creates and enables a target.

BEGIN;

CREATE TABLE IF NOT EXISTS scim_targets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL,
    name VARCHAR(100) NOT NULL,
    base_url TEXT NOT NULL,
    credential_enc BYTEA NOT NULL,
    credential_key_version SMALLINT NOT NULL,
    scope VARCHAR(20) NOT NULL,
    application_id UUID,
    delete_on_removal BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_by VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT fk_scim_targets_organization FOREIGN KEY (organization_id)
        REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_scim_targets_application FOREIGN KEY (application_id)
        REFERENCES applications(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_scim_targets_org_name ON scim_targets(organization_id, lower(name));
CREATE INDEX IF NOT EXISTS idx_scim_targets_application_id ON scim_targets(application_id);

-- Added separately so that a table created by the application at startup gets it too. An
-- application target always names its application; otherwise its scope would be empty and
-- every synchronised account would be deactivated.
ALTER TABLE scim_targets DROP CONSTRAINT IF EXISTS chk_scim_targets_scope;
ALTER TABLE scim_targets ADD CONSTRAINT chk_scim_targets_scope CHECK (
    (scope = 'application' AND application_id IS NOT NULL)
    OR (scope = 'organization' AND application_id IS NULL)
);

CREATE TABLE IF NOT EXISTS scim_target_teams (
    target_id UUID NOT NULL,
    team_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (target_id, team_id),
    CONSTRAINT fk_scim_targets_teams FOREIGN KEY (target_id)
        REFERENCES scim_targets(id) ON DELETE CASCADE,
    CONSTRAINT fk_scim_target_teams_team FOREIGN KEY (team_id)
        REFERENCES teams(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_scim_target_teams_team_id ON scim_target_teams(team_id);

COMMIT;
