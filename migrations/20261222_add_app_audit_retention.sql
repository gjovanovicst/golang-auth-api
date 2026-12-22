-- Per-application audit log retention (#57).
-- NULL means "no override": the application follows the global preset (system setting
-- AUDIT_RETENTION_DAYS) or, when that is not set, the per-severity defaults from config.

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS audit_retention_days INTEGER
        CHECK (audit_retention_days IS NULL OR (audit_retention_days >= 1 AND audit_retention_days <= 3650));

COMMENT ON COLUMN applications.audit_retention_days IS 'Per-app activity-log retention in days; NULL = global preset / severity defaults';
