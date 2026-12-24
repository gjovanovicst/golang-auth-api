-- v2.0 tenancy, PR 1: organisations above tenants and org-scoped admin membership.
-- Additive: existing tenant/application/user/API-key data is preserved; users and apps
-- remain application-scoped until the v2 identity migration. Every existing tenant gets
-- its own organisation (the default tenant gets the well-known default organisation id),
-- existing admin accounts become super-admins, and no team/membership rows are created.
-- Apply with the API stopped; the migration is transactional.

BEGIN;

CREATE TABLE IF NOT EXISTS organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE tenants ADD COLUMN IF NOT EXISTS organization_id UUID;

-- Build the tenant -> organisation mapping once. The default tenant keeps a deterministic
-- default organisation id; every other tenant gets a new organisation id.
CREATE TEMP TABLE IF NOT EXISTS v2_tenant_org_map (
    tenant_id UUID PRIMARY KEY,
    org_id UUID NOT NULL
) ON COMMIT DROP;

TRUNCATE v2_tenant_org_map;
INSERT INTO v2_tenant_org_map (tenant_id, org_id)
SELECT t.id,
       CASE
           WHEN t.id = '00000000-0000-0000-0000-000000000001' THEN t.id
           ELSE gen_random_uuid()
       END
FROM tenants t
WHERE t.organization_id IS NULL;

INSERT INTO organizations (id, name, description, created_at, updated_at)
SELECT m.org_id,
       CASE
           WHEN t.id = '00000000-0000-0000-0000-000000000001' THEN 'Default Organization'
           ELSE t.name
       END,
       '',
       COALESCE(t.created_at, CURRENT_TIMESTAMP),
       COALESCE(t.updated_at, CURRENT_TIMESTAMP)
FROM tenants t
JOIN v2_tenant_org_map m ON m.tenant_id = t.id
ON CONFLICT (id) DO NOTHING;

UPDATE tenants t
SET organization_id = m.org_id
FROM v2_tenant_org_map m
WHERE t.id = m.tenant_id AND t.organization_id IS NULL;

ALTER TABLE tenants ALTER COLUMN organization_id SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_tenants_organization_id ON tenants(organization_id);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_tenants_organization'
    ) THEN
        ALTER TABLE tenants
            ADD CONSTRAINT fk_tenants_organization
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE RESTRICT;
    END IF;
END $$;

ALTER TABLE admin_accounts
    ADD COLUMN IF NOT EXISTS is_super_admin BOOLEAN NOT NULL DEFAULT TRUE;

UPDATE admin_accounts SET is_super_admin = TRUE WHERE is_super_admin IS NULL;

CREATE TABLE IF NOT EXISTS admin_org_memberships (
    admin_id UUID NOT NULL REFERENCES admin_accounts(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    role VARCHAR(20) NOT NULL DEFAULT 'admin' CHECK (role IN ('owner', 'admin')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (admin_id, organization_id)
);

CREATE INDEX IF NOT EXISTS idx_admin_org_memberships_organization
    ON admin_org_memberships(organization_id);

COMMIT;
