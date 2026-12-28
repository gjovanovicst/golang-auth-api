-- v2.2 AI operations: optional per-organisation AI provider settings and usage metadata.
-- Additive only: existing ai_settings, assistant conversations/messages and provider rows are
-- preserved. Provider resolution and budget enforcement are delivered by later code slices.

BEGIN;

CREATE TABLE IF NOT EXISTS organization_ai_settings (
    organization_id UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    mode VARCHAR(20) NOT NULL DEFAULT 'default' CHECK (mode IN ('default', 'byo')),
    provider VARCHAR(32) NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    model VARCHAR(255) NOT NULL DEFAULT '',
    api_key_enc TEXT NOT NULL DEFAULT '',
    api_key_key_version SMALLINT NOT NULL DEFAULT 0,
    api_version VARCHAR(64) NOT NULL DEFAULT '',
    max_output_tokens INTEGER NOT NULL DEFAULT 1024,
    temperature DOUBLE PRECISION NOT NULL DEFAULT 0.2,
    timeout_seconds INTEGER NOT NULL DEFAULT 60,
    daily_token_budget BIGINT NOT NULL DEFAULT 0,
    monthly_token_budget BIGINT NOT NULL DEFAULT 0,
    per_admin_daily_token_limit BIGINT NOT NULL DEFAULT 0,
    warning_threshold_percent SMALLINT NOT NULL DEFAULT 80 CHECK (warning_threshold_percent BETWEEN 1 AND 100),
    updated_by VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Provider/model/source metadata on assistant messages supports organisation-scoped
-- usage reporting and budget accounting without a second token ledger. Historical rows
-- keep their existing zero values and are reported as legacy usage.
ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS provider VARCHAR(32) NOT NULL DEFAULT '';
ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS model VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE assistant_messages ADD COLUMN IF NOT EXISTS usage_source VARCHAR(16) NOT NULL DEFAULT 'none';

CREATE INDEX IF NOT EXISTS idx_assistant_conversations_org_created
    ON assistant_conversations (organization_id, created_at);
CREATE INDEX IF NOT EXISTS idx_assistant_messages_conversation_created
    ON assistant_messages (conversation_id, created_at);

COMMIT;
