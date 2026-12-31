# Upgrades

The API ships as a single Go binary and a Docker image. Upgrading is a restart plus
whatever migrations the release carries — but auth is the worst place to improvise, so
follow the checklist.

## Upgrading to 1.1.0

1.1.0 adds webhook secret encryption, per-endpoint retry policies, delivery filters and
redelivery, an email suppression list and sender verification. Two things must be in
place **before** the new binary starts:

1. **Set `WEBHOOK_SECRET_ENCRYPTION_KEY`** (base64, 32 bytes — `openssl rand -base64 32`)
   if the deployment has any webhook endpoint. The API encrypts the existing plaintext
   secrets on boot and refuses to start without a key, so an upgrade without it looks
   like a crash loop.
2. **Run the migrations first** (`make migrate-up`): `20261209`–`20261212` add the webhook
   secret columns, the retry-policy fields and delivery indexes, the email suppression
   table and the sender-check columns.

After the restart, sign in to *Webhooks → Deliveries* and check that the list still loads
(it now filters by status) and open *Email Servers → Suppressed addresses* once to
confirm the new page renders.

## Upgrading to 2.0.0 — organisation layer

2.0.0 is a breaking identity/tenancy release: organisations sit above tenants and
applications, end-user identity becomes organisation-level, and admins can be scoped to
organisations. Read `docs/BREAKING_CHANGES.md` and the migration notes in
[22-migrations.md](22-migrations.md) first. The design is in
[design/v2-tenancy.md](../../design/v2-tenancy.md); `20261231` is not an online migration.

### Required maintenance window

1. Announce the window and take a **verified backup**; do a restore drill if the deployment
   has not tested one recently ([Backups](23-backups.md)).
2. Stop the API (and any other writer). Do not run the identity migration while the old
   binary is serving traffic.
3. Apply all pending migrations in order with `make migrate-up`; the critical sequence is
   `20261227`–`20261231`:
   - `20261227` creates organisations, maps every existing tenant to one (the default tenant
     keeps the deterministic default organisation id), makes existing admins super-admins
     and creates admin org memberships;
   - `20261228` adds the optional organisation scope to admin API keys;
   - `20261229` creates organisation teams and team role grants;
   - `20261230` backfills user organisation/memberships and the alias table;
   - `20261231` merges duplicate users per organisation/email, moves credentials/grants,
     forces a reset when merged password hashes differ, copies 2FA when the canonical row
     has none, drops `users.app_id` and invalidates old user sessions (users must sign in
     again). `20261232`–`20261237` are the subsequent additive org-log/SCIM/AI migrations
     and can be applied by the same `make migrate-up`.
4. Start the **2.0.0** binary and watch the boot log. Existing admin sessions remain valid;
   existing global admin API keys remain global, app keys keep their application scope.
5. Verify: default organisation exists; the org switcher works; a v1.3 tenant and its
   application ids are unchanged; an org admin gets 404/403 outside their organisation;
   a user logs in after the session reset; `/profile/export` includes `organization_id`;
   admin API `X-Organization-ID` conflicts return 400 and cross-org ids return 404.
6. Keep the pre-upgrade dump until the deployment has been stable for the retention window.

### Rollback

After `20261231` has merged rows, the only supported rollback is **restore the verified
pre-migration backup and deploy the previous 1.3.x binary**. The
`20261231_org_user_identity_rollback.sql` script deliberately refuses to run; do not try to
run it against a partially migrated/merged database. Before the identity switch (only
`20261227`–`20261230` applied, no v2 write traffic), the additive rollback scripts can be
run in reverse order, and the migration fixture/rollback tests are in
`internal/database/tenancy_migration_test.go`.

## Before you upgrade

1. Read the release notes and
   [`docs/BREAKING_CHANGES.md`](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/BREAKING_CHANGES.md)
   for the versions you are crossing.
2. Take a database dump ([Backups](23-backups.md)).
3. Confirm the last restore drill met the [RPO/RTO targets](23-backups.md#recovery-objectives-rpo-rto),
   and do a scratch restore if the deployment has not tested one recently.
4. Note the current version (`docker inspect` image tag, or the binary's release).
5. Check the environment for variables that were renamed or added (`.env.example` is the
   reference).

## Upgrade

```bash
# 1. pull the new image or replace the binary
docker compose pull auth-api

# 2. apply SQL migrations that ship with the release
make migrate-up

# 3. restart
docker compose up -d auth-api

# 4. watch the boot log
docker compose logs -f auth-api
```

Successful boot ends with `Server starting on port 8080` after
`Database connected successfully!`, `Connected to Redis!` and
`Database migration check completed!`. Any `GORM AutoMigrate Warning` should be read, not
ignored.

## Post-upgrade checks

| Check | Command |
|---|---|
| Health | `curl -H "X-App-ID: $APP" http://localhost:8080/health` |
| Login still works | log in with a test account (password and 2FA) |
| Admin GUI loads | open `/gui/login` and one list page |
| Tokens still validate | `GET /auth/validate` with an existing token |
| Email sends | test email from *Email Servers* |
| Webhooks deliver | trigger a login and inspect *Webhooks → Deliveries* |

## Rollback

```bash
# 1. stop the new version
docker compose stop auth-api

# 2. roll back the schema if the release had migrations
make migrate-down

# 3. restore the previous image tag / binary
docker compose up -d auth-api

# 4. restore the dump if the migration was not reversible
```

Keep the previous image tag pinned until the upgrade has been stable for a few days.

## Versioning policy

- **Patch** (`1.0.1`) — fixes only, no schema changes that need a rollback.
- **Minor** (`1.1.0`) — features, additive schema, no breaking API changes.
- **Major** (`2.0.0`) — breaking changes, documented ahead of time in
  `docs/BREAKING_CHANGES.md` and announced in the release notes.

Release tags are immutable. `latest` follows the newest stable tag; pin an explicit
version in production.

## Multi-instance deployments

The service is stateless apart from PostgreSQL and Redis, so a rolling restart works:

1. Upgrade one instance at a time behind the load balancer.
2. Apply additive migrations **before** the first new instance starts.
3. Deploy the code that reads the new column only after the migration ran everywhere.
4. Never run destructive migrations in the same release as the code that stops using the
   old column — ship it one release apart.

Follow the [expand/contract policy](22-migrations.md#expand-contract-policy) for the
compatibility window and destructive-change checklist; a rollback that spans a destructive
migration is a restore, not just an image rollback.

## After the upgrade

Update the version in your infrastructure repository, record the date and the migration
list in your change log, and delete the pre-upgrade dump only after the retention window.

If something looks wrong — `503` on `/health`, logins that suddenly fail, webhook
deliveries turning into dead letters — work through the
[Operations runbook](26-runbook.md) before rolling back; the runbook names the log line
and metric for each failure.
