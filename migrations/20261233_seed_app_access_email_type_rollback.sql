-- Rollback for 20261233_seed_app_access_email_type.sql.
-- Removes the app-access confirmation email type, its templates and its migration seed.
-- Users/memberships are untouched; pending confirmation tokens simply expire.

BEGIN;

DELETE FROM email_templates
WHERE email_type_id = (SELECT id FROM email_types WHERE code = 'app_access_confirmation');

DELETE FROM email_types WHERE code = 'app_access_confirmation';

COMMIT;
