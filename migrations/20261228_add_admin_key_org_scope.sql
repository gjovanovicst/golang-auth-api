-- v2.0 tenancy: bind admin API keys to one organisation.
-- Additive: existing admin keys keep organization_id = NULL (global/super-admin);
-- app keys keep app_id and stay org-scoped through their application.
-- An organisation-bound admin key is deleted with its organisation (CASCADE) so it can
-- never silently become a global super-admin key. The migration is transactional.

BEGIN;

ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS organization_id UUID;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_api_keys_organization'
    ) THEN
        ALTER TABLE api_keys
            ADD CONSTRAINT fk_api_keys_organization
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_api_keys_organization_id ON api_keys(organization_id);

COMMIT;
