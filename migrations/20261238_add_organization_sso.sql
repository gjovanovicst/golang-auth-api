-- v2.1 enterprise federation: organisation domains, upstream OIDC/SAML providers,
-- external-identity links and SSO policy. Additive only: no existing table/row is changed.
-- Apply with the API running or stopped; the migration is transactional.

BEGIN;

CREATE TABLE IF NOT EXISTS organization_domains (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    domain TEXT NOT NULL,
    verification_token TEXT NOT NULL,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- A domain belongs to at most one organisation. This is the key anti-hijack invariant for
-- SSO/JIT and must not be relaxed without an explicit ownership-transfer design.
CREATE UNIQUE INDEX IF NOT EXISTS idx_organization_domains_domain ON organization_domains(domain);
CREATE INDEX IF NOT EXISTS idx_organization_domains_organization_id ON organization_domains(organization_id);

CREATE TABLE IF NOT EXISTS organization_sso_providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind VARCHAR(10) NOT NULL CHECK (kind IN ('oidc', 'saml')),
    name TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    jit_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    default_team_id UUID REFERENCES teams(id) ON DELETE SET NULL,
    allowed_email_domains JSONB NOT NULL DEFAULT '[]'::jsonb,
    oidc_issuer TEXT NOT NULL DEFAULT '',
    oidc_discovery_url TEXT NOT NULL DEFAULT '',
    oidc_client_id TEXT NOT NULL DEFAULT '',
    oidc_client_secret_enc BYTEA,
    oidc_client_secret_key_version SMALLINT,
    oidc_scopes JSONB NOT NULL DEFAULT '["openid","profile","email"]'::jsonb,
    oidc_email_claim VARCHAR(100) NOT NULL DEFAULT 'email',
    oidc_groups_claim VARCHAR(100) NOT NULL DEFAULT 'groups',
    saml_idp_entity_id TEXT NOT NULL DEFAULT '',
    saml_sso_url TEXT NOT NULL DEFAULT '',
    saml_slo_url TEXT NOT NULL DEFAULT '',
    saml_signing_certs JSONB,
    saml_metadata_xml TEXT NOT NULL DEFAULT '',
    saml_name_id_format VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_organization_sso_provider_org_name UNIQUE (organization_id, name)
);

CREATE INDEX IF NOT EXISTS idx_organization_sso_providers_organization_id ON organization_sso_providers(organization_id);
CREATE INDEX IF NOT EXISTS idx_organization_sso_providers_org_enabled ON organization_sso_providers(organization_id, enabled);

CREATE TABLE IF NOT EXISTS user_external_identities (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES organization_sso_providers(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    subject TEXT NOT NULL,
    email VARCHAR(320) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_login_at TIMESTAMPTZ,
    CONSTRAINT uq_external_provider_subject UNIQUE (provider_id, subject),
    CONSTRAINT uq_external_provider_user UNIQUE (provider_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_external_identities_provider_id ON user_external_identities(provider_id);
CREATE INDEX IF NOT EXISTS idx_user_external_identities_user_id ON user_external_identities(user_id);

CREATE TABLE IF NOT EXISTS organization_sso_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    app_id UUID REFERENCES applications(id) ON DELETE CASCADE,
    mode VARCHAR(20) NOT NULL CHECK (mode IN ('optional', 'required')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_organization_sso_policies_organization_id ON organization_sso_policies(organization_id);
CREATE INDEX IF NOT EXISTS idx_organization_sso_policies_app_id ON organization_sso_policies(app_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_organization_sso_policies_org_default
    ON organization_sso_policies(organization_id) WHERE app_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_organization_sso_policies_org_app
    ON organization_sso_policies(organization_id, app_id) WHERE app_id IS NOT NULL;

COMMIT;
