-- Rollback: 20261212_add_email_suppressions
-- Description: Drop the suppression list. Sends resume to every address afterwards,
--              including ones that hard-bounced while the table existed.

DROP TABLE IF EXISTS email_suppressions;
