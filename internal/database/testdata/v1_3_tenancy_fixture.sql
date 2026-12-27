-- Minimal v1.3 tenancy fixture for the v2.0 migration test. It contains the tables and
-- columns touched by 20261227-20261231: two tenants, three applications, admin/API-key
-- rows, a user duplicated by normalised email inside one organisation, the same email in
-- another organisation, and every credential/grant reference moved by 20261231.

CREATE TABLE tenants (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE applications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE users (
    id UUID PRIMARY KEY,
    app_id UUID NOT NULL,
    email TEXT NOT NULL,
    password_hash TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL DEFAULT '',
    first_name TEXT NOT NULL DEFAULT '',
    last_name TEXT NOT NULL DEFAULT '',
    profile_picture TEXT NOT NULL DEFAULT '',
    locale TEXT NOT NULL DEFAULT '',
    phone_number TEXT NOT NULL DEFAULT '',
    backup_email TEXT NOT NULL DEFAULT '',
    email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    phone_verified BOOLEAN NOT NULL DEFAULT FALSE,
    backup_email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    two_fa_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    two_fa_method TEXT NOT NULL DEFAULT '',
    two_fa_secret TEXT NOT NULL DEFAULT '',
    two_fa_recovery_codes JSONB,
    -- Columns present in the real v1.3 schema but not touched by the tenancy migrations are
    -- included so v2.1 JIT tests can insert the current User model without a wider fixture.
    scim_external_id TEXT NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    two_fa_previous_method TEXT NOT NULL DEFAULT '',
    two_fa_previous_secret TEXT NOT NULL DEFAULT '',
    locked_at TIMESTAMPTZ,
    lock_reason TEXT NOT NULL DEFAULT '',
    lock_expires_at TIMESTAMPTZ,
    password_history JSONB DEFAULT '[]'::jsonb,
    password_changed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_users_email ON users (email);
CREATE INDEX idx_email_app_id ON users (email, app_id);

CREATE TABLE roles (
    id UUID PRIMARY KEY,
    app_id UUID NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_system BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE user_roles (
    user_id UUID NOT NULL,
    role_id UUID NOT NULL,
    app_id UUID NOT NULL,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    assigned_by UUID,
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE social_accounts (
    id UUID PRIMARY KEY,
    app_id UUID NOT NULL,
    user_id UUID NOT NULL,
    provider TEXT NOT NULL,
    provider_user_id TEXT NOT NULL,
    email TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE web_authn_credentials (
    id UUID PRIMARY KEY,
    user_id UUID,
    app_id UUID,
    credential_id BYTEA NOT NULL,
    public_key BYTEA NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE trusted_devices (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    app_id UUID NOT NULL,
    token_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE o_id_c_auth_codes (
    id UUID PRIMARY KEY,
    app_id UUID NOT NULL,
    user_id UUID NOT NULL,
    code TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE admin_accounts (
    id UUID PRIMARY KEY,
    username TEXT NOT NULL,
    email TEXT,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_login_at TIMESTAMPTZ,
    two_fa_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    two_fa_method TEXT NOT NULL DEFAULT '',
    two_fa_secret TEXT NOT NULL DEFAULT '',
    two_fa_recovery_codes JSONB,
    magic_link_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    backup_email TEXT NOT NULL DEFAULT '',
    backup_email_verified BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE api_keys (
    id UUID PRIMARY KEY,
    key_type TEXT NOT NULL,
    name TEXT NOT NULL,
    key_hash TEXT NOT NULL,
    key_prefix TEXT NOT NULL,
    key_suffix TEXT NOT NULL,
    scopes TEXT NOT NULL DEFAULT '',
    app_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Default tenant gets the deterministic default organisation; the second tenant gets a
-- generated organisation id. IDs of tenants/applications/users are preserved.
INSERT INTO tenants (id, name, created_at, updated_at) VALUES
    ('00000000-0000-0000-0000-000000000001', 'Default Tenant', '2024-01-01 00:00:00+00', '2024-01-01 00:00:00+00'),
    ('11111111-1111-1111-1111-111111111111', 'Second Tenant', '2024-01-02 00:00:00+00', '2024-01-02 00:00:00+00');

INSERT INTO applications (id, tenant_id, name) VALUES
    ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'Default App'),
    ('33333333-3333-3333-3333-333333333333', '00000000-0000-0000-0000-000000000001', 'Second App in default org'),
    ('22222222-2222-2222-2222-222222222222', '11111111-1111-1111-1111-111111111111', 'App in second org');

INSERT INTO roles (id, app_id, name) VALUES
    ('40000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'default-admin'),
    ('40000000-0000-0000-0000-000000000002', '33333333-3333-3333-3333-333333333333', 'app2-member'),
    ('40000000-0000-0000-0000-000000000003', '22222222-2222-2222-2222-222222222222', 'other-admin');

-- Canonical user (earliest, default org) and a duplicate in the second app of the same
-- organisation with different password/2FA/profile fields. The third user has the same
-- email but lives in another organisation and must never be merged with them.
INSERT INTO users (
    id, app_id, email, password_hash, name, first_name, last_name, profile_picture,
    locale, phone_number, backup_email, email_verified, phone_verified,
    backup_email_verified, two_fa_enabled, two_fa_method, two_fa_secret,
    two_fa_recovery_codes, created_at, updated_at
) VALUES
    ('10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'User@Example.com', 'hashA', 'Alice', '', '', '', '', '', '', TRUE, FALSE, FALSE, FALSE, '', '', NULL, '2024-01-01 00:00:00+00', '2024-01-01 00:00:00+00'),
    ('10000000-0000-0000-0000-000000000002', '33333333-3333-3333-3333-333333333333', 'user@example.com ', 'hashB', 'Alicia', 'Alicia', 'Second', '', 'sr', '', 'backup@example.com', FALSE, TRUE, TRUE, TRUE, 'totp', 'secretB', '["codeB"]', '2024-02-01 00:00:00+00', '2024-02-01 00:00:00+00'),
    ('10000000-0000-0000-0000-000000000003', '22222222-2222-2222-2222-222222222222', 'user@example.com', 'hashC', 'Bob', 'Bob', 'Other', '', 'en', '', '', TRUE, FALSE, FALSE, FALSE, '', '', NULL, '2023-01-01 00:00:00+00', '2023-01-01 00:00:00+00');

INSERT INTO user_roles (user_id, role_id, app_id) VALUES
    ('10000000-0000-0000-0000-000000000001', '40000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001'),
    ('10000000-0000-0000-0000-000000000002', '40000000-0000-0000-0000-000000000002', '33333333-3333-3333-3333-333333333333');

INSERT INTO social_accounts (id, app_id, user_id, provider, provider_user_id, email) VALUES
    ('50000000-0000-0000-0000-000000000001', '33333333-3333-3333-3333-333333333333', '10000000-0000-0000-0000-000000000002', 'google', 'google-user-b', 'user@example.com');

INSERT INTO web_authn_credentials (id, user_id, app_id, credential_id, public_key, name) VALUES
    ('60000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '33333333-3333-3333-3333-333333333333', decode('6372656442', 'hex'), decode('7075626c6963', 'hex'), 'Passkey B');

INSERT INTO trusted_devices (id, user_id, app_id, token_hash) VALUES
    ('70000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '33333333-3333-3333-3333-333333333333', 'trusted-b');

INSERT INTO o_id_c_auth_codes (id, app_id, user_id, code) VALUES
    ('80000000-0000-0000-0000-000000000001', '33333333-3333-3333-3333-333333333333', '10000000-0000-0000-0000-000000000002', 'code-b');

INSERT INTO admin_accounts (id, username, email, password_hash) VALUES
    ('30000000-0000-0000-0000-000000000001', 'legacy-admin', 'admin@example.com', 'admin-hash');

INSERT INTO api_keys (id, key_type, name, key_hash, key_prefix, key_suffix, scopes, app_id) VALUES
    ('90000000-0000-0000-0000-000000000001', 'admin', 'legacy admin key', 'key-hash', 'ak_legacy', '1234', '*', NULL),
    ('90000000-0000-0000-0000-000000000002', 'app', 'legacy app key', 'app-key-hash', 'ak_legacy', '5678', '*', '00000000-0000-0000-0000-000000000001');
