-- v2.0 tenancy: breaking switch to organisation-level end-user identity.
-- Merges duplicate users by normalised email within each organisation, moves every
-- credential/grant to the earliest canonical user, records aliases, enforces one identity
-- per (organisation, email) and removes the legacy users.app_id ownership column.
--
-- Maintenance window required. Take a verified backup first; this migration deletes
-- merged user rows and cannot be reversed in SQL (see the rollback script / restore the
-- backup + previous binary). Access/session tokens issued before this migration carry no
-- org_id and are rejected by the new middleware, forcing re-login.
--
-- Password policy: when merged rows have differing password hashes (including one empty
-- password and one set password), the canonical password becomes an unusable random value
-- and the user must use forgot-password; no account silently inherits another account's
-- password. 2FA is copied to the canonical user only when the canonical row has none.

BEGIN;

-- Legacy application-identity uniqueness must go before emails are normalised/merged.
DROP INDEX IF EXISTS idx_users_email;
DROP INDEX IF EXISTS idx_email_app_id;
DROP INDEX IF EXISTS idx_users_organization_email;

UPDATE users SET email = lower(btrim(email)) WHERE email <> lower(btrim(email));

-- Duplicate rows per (organisation, normalised email), canonical = earliest created,
-- tie-break lowest UUID.
CREATE TEMP TABLE user_merge_map ON COMMIT DROP AS
WITH ranked AS (
    SELECT id,
           organization_id,
           first_value(id) OVER (
               PARTITION BY organization_id, email
               ORDER BY created_at ASC NULLS LAST, id ASC
           ) AS canonical_id,
           row_number() OVER (
               PARTITION BY organization_id, email
               ORDER BY created_at ASC NULLS LAST, id ASC
           ) AS rn
    FROM users
)
SELECT id AS old_id, canonical_id, organization_id
FROM ranked
WHERE rn > 1;

CREATE TEMP TABLE merge_groups ON COMMIT DROP AS
SELECT DISTINCT canonical_id, organization_id FROM user_merge_map;

-- Merge profile fields (canonical wins conflicts; empty values filled) and OR verified
-- flags.
WITH agg AS (
    SELECT g.canonical_id,
           MAX(NULLIF(btrim(u.name), '')) AS name,
           MAX(NULLIF(btrim(u.first_name), '')) AS first_name,
           MAX(NULLIF(btrim(u.last_name), '')) AS last_name,
           MAX(NULLIF(u.profile_picture, '')) AS profile_picture,
           MAX(NULLIF(u.locale, '')) AS locale,
           MAX(NULLIF(u.phone_number, '')) AS phone_number,
           MAX(NULLIF(u.backup_email, '')) AS backup_email,
           BOOL_OR(COALESCE(u.email_verified, false)) AS email_verified,
           BOOL_OR(COALESCE(u.phone_verified, false)) AS phone_verified,
           BOOL_OR(COALESCE(u.backup_email_verified, false)) AS backup_email_verified
    FROM merge_groups g
    JOIN users c ON c.id = g.canonical_id
    JOIN users u ON u.organization_id = g.organization_id AND u.email = c.email
    GROUP BY g.canonical_id
)
UPDATE users c
SET name = COALESCE(NULLIF(c.name, ''), agg.name, c.name),
    first_name = COALESCE(NULLIF(c.first_name, ''), agg.first_name, c.first_name),
    last_name = COALESCE(NULLIF(c.last_name, ''), agg.last_name, c.last_name),
    profile_picture = COALESCE(NULLIF(c.profile_picture, ''), agg.profile_picture, c.profile_picture),
    locale = COALESCE(NULLIF(c.locale, ''), agg.locale, c.locale),
    phone_number = COALESCE(NULLIF(c.phone_number, ''), agg.phone_number, c.phone_number),
    backup_email = COALESCE(NULLIF(c.backup_email, ''), agg.backup_email, c.backup_email),
    email_verified = COALESCE(c.email_verified, false) OR agg.email_verified,
    phone_verified = COALESCE(c.phone_verified, false) OR agg.phone_verified,
    backup_email_verified = COALESCE(c.backup_email_verified, false) OR agg.backup_email_verified,
    updated_at = CURRENT_TIMESTAMP
FROM agg
WHERE c.id = agg.canonical_id;

-- Differing password hashes (including empty vs set) force a password reset.
WITH hashes AS (
    SELECT g.canonical_id,
           COUNT(DISTINCT COALESCE(u.password_hash, '')) AS variants
    FROM merge_groups g
    JOIN users c ON c.id = g.canonical_id
    JOIN users u ON u.organization_id = g.organization_id AND u.email = c.email
    GROUP BY g.canonical_id
)
UPDATE users c
SET password_hash = '!' || md5(random()::text || clock_timestamp()::text)
FROM hashes h
WHERE c.id = h.canonical_id AND h.variants > 1;

-- Copy 2FA from the earliest enabled duplicate if the canonical row has none. If both
-- have 2FA the canonical configuration (including recovery codes) is kept.
UPDATE users c
SET two_fa_enabled = src.two_fa_enabled,
    two_fa_method = src.two_fa_method,
    two_fa_secret = src.two_fa_secret,
    two_fa_recovery_codes = src.two_fa_recovery_codes
FROM merge_groups g
JOIN LATERAL (
    SELECT u.two_fa_enabled, u.two_fa_method, u.two_fa_secret, u.two_fa_recovery_codes
    FROM users u
    JOIN users c2 ON c2.id = g.canonical_id
    WHERE u.organization_id = g.organization_id
      AND u.email = c2.email
      AND COALESCE(u.two_fa_enabled, false)
    ORDER BY u.created_at ASC NULLS LAST, u.id ASC
    LIMIT 1
) src ON true
WHERE c.id = g.canonical_id AND NOT COALESCE(c.two_fa_enabled, false);

-- Move every reference from merged rows to the canonical user. Historical activity_logs
-- intentionally keep their old user_id (no FK) per design.
DO $$
DECLARE
    m RECORD;
BEGIN
    FOR m IN SELECT old_id, canonical_id FROM user_merge_map LOOP
        UPDATE user_aliases SET canonical_user_id = m.canonical_id WHERE canonical_user_id = m.old_id;

        UPDATE social_accounts SET user_id = m.canonical_id WHERE user_id = m.old_id;
        UPDATE web_authn_credentials SET user_id = m.canonical_id WHERE user_id = m.old_id;
        UPDATE trusted_devices SET user_id = m.canonical_id WHERE user_id = m.old_id;
        UPDATE o_id_c_auth_codes SET user_id = m.canonical_id WHERE user_id = m.old_id;

        INSERT INTO user_roles (user_id, role_id, app_id, assigned_at, assigned_by)
        SELECT m.canonical_id, role_id, app_id, assigned_at, assigned_by
        FROM user_roles WHERE user_id = m.old_id
        ON CONFLICT (user_id, role_id) DO NOTHING;
        DELETE FROM user_roles WHERE user_id = m.old_id;

        INSERT INTO team_members (team_id, user_id, added_at)
        SELECT team_id, m.canonical_id, added_at
        FROM team_members WHERE user_id = m.old_id
        ON CONFLICT (team_id, user_id) DO NOTHING;
        DELETE FROM team_members WHERE user_id = m.old_id;

        INSERT INTO user_app_memberships (user_id, app_id, source, created_at)
        SELECT m.canonical_id, app_id, source, created_at
        FROM user_app_memberships WHERE user_id = m.old_id
        ON CONFLICT (user_id, app_id) DO NOTHING;
        DELETE FROM user_app_memberships WHERE user_id = m.old_id;

        INSERT INTO user_aliases (old_user_id, organization_id, canonical_user_id, merged_at)
        SELECT m.old_id, organization_id, m.canonical_id, CURRENT_TIMESTAMP
        FROM users WHERE id = m.old_id
        ON CONFLICT (old_user_id) DO UPDATE SET canonical_user_id = EXCLUDED.canonical_user_id;

        DELETE FROM users WHERE id = m.old_id;
    END LOOP;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_org_email ON users (organization_id, lower(email));
CREATE INDEX IF NOT EXISTS idx_users_organization_id ON users (organization_id);

-- app_id no longer owns identity. Dropping it also drops idx_users_app_id.
ALTER TABLE users DROP COLUMN IF EXISTS app_id CASCADE;

COMMIT;
