-- v2.0: deployment-wide AI provider settings.
-- The API key is stored AES-256-GCM encrypted with the webhook rotation keyring; only
-- ciphertext and its key version are stored. The settings are super-admin editable.

BEGIN;

CREATE TABLE IF NOT EXISTS ai_settings (
    id VARCHAR(32) PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    provider VARCHAR(32) NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    model VARCHAR(255) NOT NULL DEFAULT '',
    api_key_enc TEXT NOT NULL DEFAULT '',
    api_key_key_version SMALLINT NOT NULL DEFAULT 0,
    api_version VARCHAR(64) NOT NULL DEFAULT '',
    max_output_tokens INTEGER NOT NULL DEFAULT 1024,
    temperature DOUBLE PRECISION NOT NULL DEFAULT 0.2,
    timeout_seconds INTEGER NOT NULL DEFAULT 60,
    updated_by VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO ai_settings (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

COMMIT;
