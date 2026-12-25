-- v2.0 tenancy: organisation scope on activity logs.
-- Adds activity_logs.organization_id, backfills it from app -> tenant -> organisation
-- and indexes it. Existing rows stay readable; the column is nullable so logs for legacy
-- rows or actions without an app remain valid. New logs written by the log service are
-- stamped with the organisation of their application.
-- Rollback script: 20261232_add_activity_log_org_rollback.sql.

BEGIN;

ALTER TABLE activity_logs ADD COLUMN IF NOT EXISTS organization_id UUID;

UPDATE activity_logs al
SET organization_id = t.organization_id
FROM applications a
JOIN tenants t ON t.id = a.tenant_id
WHERE al.app_id = a.id
  AND al.organization_id IS NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_activity_logs_organization'
    ) THEN
        ALTER TABLE activity_logs
            ADD CONSTRAINT fk_activity_logs_organization
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_activity_logs_organization_id ON activity_logs (organization_id);

COMMIT;
