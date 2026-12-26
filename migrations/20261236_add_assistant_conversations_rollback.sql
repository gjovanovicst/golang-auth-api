-- Rollback for 20261236_add_assistant_conversations.sql.
-- Removes all persisted assistant conversations/messages. Provider settings (20261235) and
-- the admin GUI remain intact.

BEGIN;

DROP TABLE IF EXISTS assistant_messages;
DROP TABLE IF EXISTS assistant_conversations;

COMMIT;
