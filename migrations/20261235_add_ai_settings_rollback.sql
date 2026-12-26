-- Rollback for 20261235_add_ai_settings.sql.
-- Removes the deployment-wide AI provider settings, including the encrypted provider key.
-- Conversations/tools are separate later migrations; providers configured via environment
-- variables are unaffected.

BEGIN;

DROP TABLE IF EXISTS ai_settings;

COMMIT;
