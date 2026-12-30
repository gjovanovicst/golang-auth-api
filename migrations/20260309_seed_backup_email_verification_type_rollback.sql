-- Rollback: Remove backup_email_verification email type and default template
-- Date: 2026-12-30

-- Remove the default global template first (foreign-key dependency).
DELETE FROM email_templates
WHERE app_id IS NULL
  AND email_type_id = (SELECT id FROM email_types WHERE code = 'backup_email_verification');

-- Remove the email type.
DELETE FROM email_types WHERE code = 'backup_email_verification';

-- Remove migration record.
DELETE FROM schema_migrations WHERE version = '20260309_seed_backup_email_verification_type';
