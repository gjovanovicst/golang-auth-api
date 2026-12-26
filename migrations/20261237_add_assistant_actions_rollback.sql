-- Rollback for 20261237_add_assistant_actions.sql.
-- Removes pending/completed assistant action records; conversations/messages and provider
-- settings remain intact.

BEGIN;

DROP TABLE IF EXISTS assistant_actions;

COMMIT;
