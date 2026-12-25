-- v2.0 tenancy: foundation for organisation-level end-user identity.
-- Additive in behaviour for now: users keep app_id and existing authentication remains
-- application-scoped until the next breaking migration merges duplicates and switches
-- auth/membership enforcement. This step:
--   * adds users.organization_id (backfilled app -> tenant -> organisation, NOT NULL),
--   * creates user_app_memberships and backfills one direct membership per existing user,
--   * creates user_aliases for the upcoming merge of duplicate org identities,
--   * indexes the future (organisation, lower(email)) lookup (not unique until merged).
-- Apply with the API stopped; the migration is transactional and has a rollback script.

BEGIN;

ALTER TABLE users ADD COLUMN IF NOT EXISTS organization_id UUID;

UPDATE users u
SET organization_id = t.organization_id
FROM applications a
JOIN tenants t ON t.id = a.tenant_id
WHERE u.app_id = a.id
  AND u.organization_id IS NULL;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE organization_id IS NULL) THEN
        RAISE EXCEPTION 'cannot set users.organization_id NOT NULL: some users have no organisation via app -> tenant';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_users_organization'
    ) THEN
        ALTER TABLE users
            ADD CONSTRAINT fk_users_organization
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE;
    END IF;
END $$;

ALTER TABLE users ALTER COLUMN organization_id SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_users_organization_id ON users (organization_id);
CREATE INDEX IF NOT EXISTS idx_users_organization_email ON users (organization_id, lower(email));

CREATE TABLE IF NOT EXISTS user_app_memberships (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    app_id UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    source VARCHAR(20) NOT NULL DEFAULT 'registration',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, app_id)
);

CREATE INDEX IF NOT EXISTS idx_user_app_memberships_app_id ON user_app_memberships (app_id);

INSERT INTO user_app_memberships (user_id, app_id, source, created_at)
SELECT id, app_id, 'registration', created_at
FROM users
ON CONFLICT (user_id, app_id) DO NOTHING;

CREATE TABLE IF NOT EXISTS user_aliases (
    old_user_id UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    canonical_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    merged_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_user_aliases_organization_id ON user_aliases (organization_id);
CREATE INDEX IF NOT EXISTS idx_user_aliases_canonical_user_id ON user_aliases (canonical_user_id);

COMMIT;
