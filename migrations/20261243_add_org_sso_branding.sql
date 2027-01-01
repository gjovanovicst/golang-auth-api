-- v2.6 enterprise identity: optional per-organisation branding for the SSO login
-- surface. Additive only: existing organisations, domains, providers and policies are
-- unchanged. Empty fields deliberately fall back to the organisation name and theme.

BEGIN;

CREATE TABLE IF NOT EXISTS organization_sso_branding (
    organization_id UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    display_name VARCHAR(100) NOT NULL DEFAULT '',
    logo_url TEXT NOT NULL DEFAULT '',
    primary_color VARCHAR(9) NOT NULL DEFAULT '',
    secondary_color VARCHAR(9) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

COMMIT;
