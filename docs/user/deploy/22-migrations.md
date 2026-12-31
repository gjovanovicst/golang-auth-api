# Migrations

The schema has two layers, and understanding which one owns what prevents most
deployment surprises.

## 1. GORM auto-migration (runs on every boot)

On startup `MigrateDatabase()` calls `AutoMigrate` for every model. It is additive and
idempotent:

- creates missing tables, columns and indexes;
- never drops a column, never changes a column type;
- logs a warning and continues if a SQL migration conflicts with a model.

This is why a fresh database "just works" — and why anything destructive (renames, type
changes, `NOT NULL` on existing data) must be a SQL migration.

## 2. SQL migrations (`migrations/*.sql`)

Versioned files applied in filename order and tracked in `schema_migrations`:

```
migrations/
  20260105_add_multi_tenancy.sql
  20260105_add_multi_tenancy_rollback.sql
  20260301_seed_rbac_defaults.sql
  …
```

The `_rollback.sql` sibling reverses the change. Each forward file should be idempotent
(`IF NOT EXISTS`, `ON CONFLICT DO NOTHING`) because the runner does not wrap every file in
a transaction and may be re-run on a database whose auto-migration already added a column.

## Applying them

```bash
make migrate-up        # apply every pending .sql, skip rollback files
make migrate-status    # show tables (inside the Docker database)
make migrate-list      # list files
make migrate-down      # roll back the last applied migration
```

The Make targets talk to the database **inside the `auth_db` container**, which is the
Docker Compose setup. When you run PostgreSQL elsewhere, use the scripts directly with
your connection:

```bash
PGPASSWORD=… psql -h localhost -p 5432 -U postgres -d auth_db \
  -v ON_ERROR_STOP=1 -f migrations/20260105_add_multi_tenancy.sql
```

## Writing a migration

1. Copy `migrations/TEMPLATE.md` and create `<date>_<description>.sql` plus the
   `_rollback.sql` sibling.
2. Prefer `CREATE TABLE IF NOT EXISTS`, `ADD COLUMN IF NOT EXISTS`,
   `CREATE INDEX IF NOT EXISTS`.
3. Seed data with `ON CONFLICT DO NOTHING` so re-runs are safe.
4. Test on a scratch database: apply, roll back, apply again.
5. Record it in `migrations/MIGRATIONS_LOG.md` and, when behaviour changes, in
   `CHANGELOG.md`.

## Expand/contract policy

For a schema change that must be deployable without downtime, use an expand/contract
sequence rather than changing the schema and code in one release:

1. **Expand** — apply an additive migration (new nullable column, new table, new index)
   and deploy code that tolerates both the old and new shapes. Do not remove or rename
   anything yet.
2. **Backfill** — populate the new shape in an idempotent, batched migration. Keep the old
   shape authoritative until every replica can read the new one.
3. **Migrate reads/writes** — deploy code that writes and reads the new shape while still
   tolerating old rows; verify with contract and smoke tests.
4. **Contract** — in a later release, after the compatibility window and a verified backup,
   drop the old column/table/index. Never drop the old shape in the same release as the
   code that stops using it; rollback then becomes a restore instead of an image rollback.

Rolling deploys must keep at least the previous image and current image compatible at the
same time. A migration that cannot be reversed must have a rollback script that refuses to
run rather than silently losing data (see `20261231_org_user_identity`), and the upgrade
must use a verified pre-migration backup.

### Destructive-change checklist

Before any drop, type narrowing, rewrite or backfill that locks a large table:

- [ ] The previous and next binary both work against the schema at each deploy step.
- [ ] A fresh pre-migration dump exists and its restore was verified (see [Backups](23-backups.md)).
- [ ] The rollback script and the forward-fix plan are written and reviewed.
- [ ] The maintenance window/announcement and stop-the-writer requirement are explicit.
- [ ] A post-migration check proves row counts and the application's critical paths.
- [ ] The old shape is removed in a later release, not in the same one as the code change.

Every forward migration must have a `_rollback.sql` sibling. `make migration-inventory`
enforces that inventory rule in CI; the PostgreSQL migration fixture tests cover the
critical migration sequences separately. Long-running index creation should use
`CREATE INDEX CONCURRENTLY` outside an explicit transaction, where the deployment's
maintenance policy permits it.

## The multi-tenancy baseline

`20260105_add_multi_tenancy.sql` creates `tenants`, `applications` and
`oauth_provider_configs`, and backfills `app_id` on existing rows. It assumes the legacy
single-tenant tables already exist (users, social_accounts, activity_logs). On a brand-new
database the auto-migration creates those tables first, so apply it **after** the first
boot.

`oauth_provider_configs` and `tenants` are now also covered by `AutoMigrate`, so a
database that was never touched by the SQL migration still gets the tables and indexes it
needs — but seeding the default tenant/application still comes from the SQL file.

`20261227_add_organizations.sql` (v2.0 tenancy, PR 1) adds the organisation layer above
tenants: it creates `organizations`, adds `tenants.organization_id` and backfills one
organisation per existing tenant (the default tenant gets the well-known default
organisation id), adds `admin_accounts.is_super_admin` (all existing admins become
super-admins) and creates `admin_org_memberships`. The migration is transactional and has
a rollback script; `AutoMigrate` also creates the tables and the API ensures the default
organisation exists, so a fresh development database works before the SQL migration is
applied. User and application scoping is unchanged by this step.

`20261228_add_admin_key_org_scope.sql` adds nullable `api_keys.organization_id` for
organization-bound admin API keys (existing admin keys keep NULL and remain global
super-admin keys; app keys keep `app_id`) with an index and a foreign key to
`organizations` using `ON DELETE CASCADE`, so an org-bound key can never silently become a
global key when its organization is deleted. It is additive, transactional and has a
rollback script. The admin membership table (`admin_org_memberships`) already exists from
`20261227`.

`20261229_add_teams.sql` creates `teams`, `team_members` and `team_roles` for
organisation-level teams and their application role grants, with foreign keys to
organizations, users, applications and roles and indexes for role/membership lookups.
It is additive, transactional and has a rollback script; `AutoMigrate` also creates the
tables (without the SQL foreign keys), and team deletion removes memberships/grants
explicitly so AutoMigrate-only databases stay consistent. User rows remain
application-scoped until the org-level identity migration; team-member user ids are
preserved/remapped by that migration.

`20261230_org_user_identity_foundation.sql` is the first, non-breaking step of the
org-level user identity migration: it adds `users.organization_id` (backfilled from
app → tenant and made NOT NULL), creates `user_app_memberships` and backfills one direct
membership per existing user, creates `user_aliases` for the upcoming merge of duplicate
org identities, and adds a non-unique `(organization_id, lower(email))` index (it becomes
unique after duplicates are merged in the following breaking migration). New users created
through registration, social login or admin import already store their organisation and a
membership. Authentication/token semantics stay application-scoped until that next
migration; `users.app_id` is still present and authoritative for existing auth. The
migration is transactional with a rollback script.

`20261231_org_user_identity.sql` is the **breaking** org-identity switch (maintenance
window and verified backup required). It normalises emails, merges duplicate users per
(organisation, normalised email) into the earliest canonical user, merges profile fields
and verified flags, forces a password reset when password hashes differ (including empty
vs set), copies 2FA from an enabled duplicate only when the canonical row has none, moves
social accounts, passkeys, trusted devices, OIDC auth codes, roles and team memberships
(and memberships) to the canonical user, writes `user_aliases`, enforces a unique
`(organisation, lower(email))` identity and drops `users.app_id` (the column no longer
owns identity). Historical activity rows keep their old user ids. Access tokens issued
before the switch lack `org_id` and are rejected, forcing re-login. **Rollback is not
possible in SQL** — restore the verified pre-migration backup and deploy the previous
binary; the rollback script deliberately refuses to run so a partially merged database
cannot be silently reverted. Existing login/refresh, registration (generic response for an
existing org email, access confirmation for a new application), password reset, 2FA and
deletion flows expect this migration to be applied before the v2.0 binary serves traffic.

`20261232_add_activity_log_org.sql` adds nullable `activity_logs.organization_id`,
backfills it from app → tenant → organisation and indexes it (FK to organizations with
`ON DELETE SET NULL`). New activity logs written by the log service are stamped with their
application's organisation; organisation-scoped log queries use this column. It has a
rollback script.

`20261233_seed_app_access_email_type.sql` registers the system email type
`app_access_confirmation` and seeds its global default template so the new single-use
application access confirmation email is manageable in the email admin UI (the email
service keeps a hardcoded fallback template). It has a rollback script that removes the
templates and the email type.

`20261234_add_scim_foundation.sql` adds the SCIM foundation: `scim_tokens` (organisation-scoped
bearer tokens stored only as SHA-256 hashes, with label/prefix/creator/last-used/revocation
metadata) and optional `scim_external_id` columns on `users` and `teams` for IdP mapping.
Users map to organisation identities, teams map to SCIM Groups; app access remains
membership/team-role driven. The migration is additive and has a rollback script.

`20261235_add_ai_settings.sql` creates the deployment-wide `ai_settings` row (`default`) for
the admin AI assistant provider configuration. The provider API key is stored AES-256-GCM
encrypted with the existing webhook keyring (ciphertext + key version only); the row also
holds enabled/provider/base URL/model/API version/token/temperature/timeout/updated-by.
Environment variables override stored values and `AI_API_KEY` is runtime-only. Additive with
a rollback script that removes the settings row/table; chat/tool conversations and pending
actions are added by 20261236/20261237.

`20261236_add_assistant_conversations.sql` creates `assistant_conversations` (admin_id,
organization_id, title, timestamps; cascades from admin/organisation) and
`assistant_messages` (role, content, tool_calls/tool_results JSONB, per-message input/output
tokens; cascades from the conversation). Conversations are admin- and org-scoped; chat
content is not written to `ADMIN_ACTION`, and retention cleanup deletes conversations older
than `AI_CONVERSATION_RETENTION_DAYS`. Additive, with a rollback that drops both tables.

`20261237_add_assistant_actions.sql` creates `assistant_actions`, the pending/completed
state for human-confirmed assistant write tools: admin/org/conversation/session binding,
allowlisted canonical args + hash, summary/target/app id, 10-minute expiry, status and
idempotent execution result. It cascades from conversations/admin/organisation and has a
rollback script; pending/cancelled actions are not audit mutations.

`20261238_add_organization_sso.sql` creates the v2.1 federation foundation:
`organization_domains` (globally unique DNS-verified email domains and their TXT challenge),
`organization_sso_providers` (per-organisation OIDC/SAML configuration; OIDC client secrets
encrypted with the versioned webhook keyring, never returned), `user_external_identities`
(immutable provider subject → organisation user links) and `organization_sso_policies`
(org default plus optional per-application `optional`/`required` mode, enforced with partial
unique indexes). It is additive, changes no existing row or token, and has a rollback that
drops only these tables. The admin API for domains/providers and the OIDC login/callback/
JIT flow are delivered incrementally under issue #133; see
[Enterprise SSO (OIDC)](28-enterprise-sso.md). SAML, policy enforcement and GUI remain in
the v2.1 milestone.

## Checking the schema

```bash
# tables and row counts
psql -c "select table_name from information_schema.tables where table_schema='public' order by 1;"

# which migrations the runner recorded
psql -c "select version, applied_at, success from schema_migrations order by applied_at;"
```

## Rolling back a failed deployment

1. Stop the API (the old binary talks to the old schema).
2. Apply the failing migration's `_rollback.sql`.
3. Restore the previous image/binary.
4. Fix forward with a **new** migration — never edit an applied one.
