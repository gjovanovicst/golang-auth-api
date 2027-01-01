-- v2.6 enterprise federation foundation: per-application SAML 2.0 IdP configuration and
-- registered service providers. Additive only: no existing table, row or credential is
-- changed. Signing private keys and SP metadata live in new tables; the admin API/GUI
-- exposes only public certificate material from the metadata endpoint.

BEGIN;

CREATE TABLE IF NOT EXISTS saml_idp_configs (
    application_id UUID PRIMARY KEY REFERENCES applications(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    entity_id VARCHAR(500) NOT NULL DEFAULT '',
    current_key_id VARCHAR(100) NOT NULL DEFAULT '',
    signing_key_enc BYTEA,
    signing_key_key_version SMALLINT NOT NULL DEFAULT 0,
    current_certificate_pem TEXT NOT NULL DEFAULT '',
    previous_key_id VARCHAR(100) NOT NULL DEFAULT '',
    previous_certificate_pem TEXT NOT NULL DEFAULT '',
    previous_key_retire_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS saml_service_providers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    acs_url TEXT NOT NULL,
    slo_url TEXT NOT NULL DEFAULT '',
    name_id_format VARCHAR(50) NOT NULL DEFAULT 'persistent',
    attribute_mapping JSONB NOT NULL DEFAULT '{}'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    metadata_xml TEXT NOT NULL DEFAULT '',
    signing_certificates JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_saml_service_provider_app_entity UNIQUE (application_id, entity_id)
);

CREATE INDEX IF NOT EXISTS idx_saml_service_providers_application_id
    ON saml_service_providers(application_id);

COMMIT;
