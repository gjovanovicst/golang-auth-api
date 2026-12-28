-- Rollback for 20261239_add_ai_operations.sql. Only the v2.2 AI operations objects are
-- removed; deployment AI settings, assistant conversations/messages and provider rows keep
-- their existing data.

BEGIN;

DROP INDEX IF EXISTS idx_assistant_messages_conversation_created;
DROP INDEX IF EXISTS idx_assistant_conversations_org_created;

ALTER TABLE assistant_messages DROP COLUMN IF EXISTS usage_source;
ALTER TABLE assistant_messages DROP COLUMN IF EXISTS model;
ALTER TABLE assistant_messages DROP COLUMN IF EXISTS provider;

DROP TABLE IF EXISTS organization_ai_settings;

COMMIT;
