-- v2.6 enterprise identity: external admin identities for admin GUI SSO. Additive only:
-- existing admin accounts, organisation SSO providers and user federation rows are
-- unchanged. Links are keyed by the provider's immutable subject, never by email.

BEGIN;

CREATE TABLE IF NOT EXISTS admin_external_identities (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE CASCADE,
    provider_id UUID NOT NULL REFERENCES organization_sso_providers(id) ON DELETE CASCADE,
    subject TEXT NOT NULL,
    email VARCHAR(320) NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_login_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_admin_external_provider_subject UNIQUE (provider_id, subject),
    CONSTRAINT uq_admin_external_provider_admin UNIQUE (provider_id, admin_id)
);

CREATE INDEX IF NOT EXISTS idx_admin_external_identities_admin_id
    ON admin_external_identities(admin_id);
CREATE INDEX IF NOT EXISTS idx_admin_external_identities_provider_id
    ON admin_external_identities(provider_id);

COMMIT;
