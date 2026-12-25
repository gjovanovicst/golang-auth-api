-- v2.0: SCIM 2.0 foundation.
-- Adds hashed, organisation-scoped SCIM bearer tokens and optional externalId mappings on
-- organisation identities and teams (SCIM Groups). Users map to organisation identities;
-- teams map to SCIM Groups; app access remains membership/team-role driven.

BEGIN;

CREATE TABLE IF NOT EXISTS scim_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    label VARCHAR(255) NOT NULL,
    token_hash VARCHAR(64) NOT NULL UNIQUE,
    token_prefix VARCHAR(16) NOT NULL DEFAULT '',
    created_by VARCHAR(255) NOT NULL DEFAULT '',
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_scim_tokens_organization_id ON scim_tokens (organization_id);

ALTER TABLE users ADD COLUMN IF NOT EXISTS scim_external_id VARCHAR(255);
ALTER TABLE teams ADD COLUMN IF NOT EXISTS scim_external_id VARCHAR(255);

CREATE INDEX IF NOT EXISTS idx_users_org_scim_external ON users (organization_id, scim_external_id);
CREATE INDEX IF NOT EXISTS idx_teams_org_scim_external ON teams (organization_id, scim_external_id);

COMMIT;
