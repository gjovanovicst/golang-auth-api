-- v2.0: assistant pending actions for human-confirmed write tools.
-- An action is bound to one admin, organisation, session and conversation; it stores only
-- allowlisted, canonical non-secret arguments and expires after 10 minutes. The execution
-- result is stored for idempotent re-confirmation; pending/cancelled actions are not audit
-- mutations.

BEGIN;

CREATE TABLE IF NOT EXISTS assistant_actions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES assistant_conversations(id) ON DELETE CASCADE,
    admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    session_id VARCHAR(128) NOT NULL DEFAULT '',
    tool_name VARCHAR(100) NOT NULL,
    args JSONB NOT NULL DEFAULT '{}'::jsonb,
    args_hash VARCHAR(64) NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',
    app_id UUID REFERENCES applications(id) ON DELETE SET NULL,
    requires_typed_confirmation BOOLEAN NOT NULL DEFAULT FALSE,
    confirmation_word VARCHAR(40) NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    result TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_assistant_actions_admin_org ON assistant_actions (admin_id, organization_id);
CREATE INDEX IF NOT EXISTS idx_assistant_actions_conversation ON assistant_actions (conversation_id);
CREATE INDEX IF NOT EXISTS idx_assistant_actions_status_expires ON assistant_actions (status, expires_at);

COMMIT;
