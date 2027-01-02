# Operations runbook

What to look at, what to do, and what to say when the Auth API misbehaves in
production. This is the page to open at 03:00; the [configuration reference](20-configuration.md)
and [upgrade checklist](24-upgrades.md) explain *why* things are configured the way
they are.

Everything below assumes the API runs from the Docker image
(`ghcr.io/gjovanovicst/golang-auth-api`) with PostgreSQL and Redis reachable through
the variables in `.env`.

For capacity sizing, SLO/alert targets and the compact dependency recovery matrix, see
[Capacity, SLOs and incident recovery](35-capacity-slo-runbooks.md). For load and
failure drills see [Reliability verification](34-reliability-verification.md).

---

## 1. Is it up?

### Health

```bash
curl -s -H "X-App-ID: 00000000-0000-0000-0000-000000000001" \
  http://localhost:8080/health | jq
```

`X-App-ID` is mandatory: `/health` lives behind the same app-context middleware as the
rest of the public API, so a call without it answers `400`.

| HTTP | Body | Meaning |
|---|---|---|
| `200` | `"status": "healthy"` | Database, Redis (and SMTP, when configured) answer |
| `503` | `"status": "unhealthy"` | At least one dependency is `down`; the body names it |

Each component reports `status` (`up`, `down`, `unconfigured`), a latency in
milliseconds, and an error string when it failed. The probes use short timeouts
(3 s for PostgreSQL), so a healthy-but-slow database shows up as `down` before the
request times out — check the database itself before restarting the API.

`smtp: unconfigured` is **not** a failure: it means no global SMTP settings are set
because the application sends mail through per-app `EmailServerConfig` rows. Treat it
as a warning only when that app is supposed to send mail.

### Liveness and readiness

Use `/livez` for process-restart probes and `/readyz` for traffic routing. Both are
public, require no `X-App-ID`, and are unaffected by app-level rate limits:

```bash
curl -s http://localhost:8080/livez | jq     # process alive: {"status":"alive"}
curl -s http://localhost:8080/readyz | jq   # dependencies + drain state
```

- `/livez` returns `200` while the process can serve HTTP, even if PostgreSQL/Redis are
  down; do not use it to decide whether to send traffic.
- `/readyz` returns `200` only when PostgreSQL answers, configured Redis answers and the
  instance is not draining. It returns `503` with `status: "draining"` during shutdown or
  `status: "not_ready"` with per-component checks when a dependency is down. SMTP is not a
  readiness dependency.
- `/health` remains the detailed compatibility endpoint and still requires `X-App-ID`.

`SHUTDOWN_TIMEOUT_SECONDS` (default 30) bounds graceful shutdown: the API stops accepting
new requests, `/readyz` flips to 503, in-flight HTTP requests drain, and the webhook worker
and its in-flight deliveries are given the remaining budget. Kubernetes/Compose probes
should use `/livez` and `/readyz`, not `/health`.

### Metrics

Prometheus exposition lives at `/metrics` and requires the admin key, because the
counters expose internal telemetry:

```bash
curl -s -H "X-Admin-API-Key: $ADMIN_API_KEY" http://localhost:8080/metrics | grep -E '^(http|auth|db|active|webhook|email|rate)'
```

| Metric | Watch for |
|---|---|
| `http_requests_total{method,path,status_code}` | `5xx` rate climbing on one path |
| `http_request_duration_seconds` | p95 above your latency budget |
| `auth_login_success_total` / `auth_login_failure_total{reason}` | failure spikes = credential stuffing or a broken client |
| `auth_register_total`, `auth_logout_total` | drops to zero = clients cannot reach you |
| `db_connections_open`, `db_connections_in_use`, `db_connections_idle` | `in_use` pinned at the pool limit |
| `active_sessions_total` | sudden drop = Redis flushed or restarted |
| `webhook_pending_retries` | sustained > 100 (10 min) = a receiver is down or too slow; sampled by the retry worker every 30 s |
| `webhook_delivery_attempts_total{outcome}` | rising failure share; outcome is `success`, `http_error`, `transport_error` or `sign_error` |
| `webhook_dead_letters_total{reason}` | any increase = an event will never be delivered again (`exhausted`, `disabled`, `sign_error`) — investigate, then redeliver |
| `webhook_delivery_latency_seconds{outcome}` | p95 approaching the 10 s per-attempt timeout |
| `email_suppressed_sends_total{reason}` | a spike after a bounce wave is expected; a steady rise means the list is too broad |
| `email_send_failures_total{stage}` | `send` failures = SMTP problem; `template`/`render` = a broken template |
| `rate_limit_rejections_total{limiter}` | sustained rejections on `api:login` = attack or a limit set too tight for real traffic |
| `rate_limit_redis_errors_total{limiter}` | Redis errors while checking a limiter; correlate with Redis health |
| `rate_limit_fallbacks_total{limiter}` | requests checked by per-instance memory under the default `fallback` policy |
| `rate_limit_fail_closed_rejections_total{limiter}` | `503` rejections while Redis is unavailable under `fail_closed` |
| `shared_state_errors_total{store,operation}` | any increase = social or SSO/SAML sign-ins or admin sessions/step-up are being refused because Redis failed; correlate with Redis health |
| `shared_state_rejections_total{store,reason}` | `replayed` on `saml_replay` = a SAML message was presented twice — investigate; `missing` = expired or already used login state, some is normal |

Every label is a fixed, small set (`outcome`, `reason`, `stage`, `limiter`, `store`, `operation`); there are no
per-application or per-address labels, so the series stay cheap and aggregate cleanly.
Per-application detail lives in the database and the admin GUI.

The same numbers are rendered for humans at **/gui/monitoring/metrics**.

### Reverse proxy and client IP

`TRUSTED_PROXIES` defaults to empty, which means the API uses the TCP peer address and
ignores client-supplied `X-Forwarded-For`/`X-Real-IP` headers. If the API is behind nginx,
HAProxy or a load balancer, set `TRUSTED_PROXIES` to the proxy's IP or CIDR (e.g.
`127.0.0.1` or `10.0.0.0/8`) and make the proxy overwrite those headers for client requests.
Do not trust proxy headers unless the direct peer is your own proxy; rate limits, IP rules
and audit entries all use this resolved client IP.

---

## 2. What to alert on (log lines)

The API logs to stdout, one line per event, no JSON. Grep for these:

| Signal | Line | Meaning | First action |
|---|---|---|---|
| Start-up failure | `Could not connect to Redis: ...` | Redis unreachable at boot; process exits | Fix Redis, restart |
| Start-up failure | `Failed to connect to database: ...` | PostgreSQL unreachable at boot | Check the database and `DB_*`, restart |
| Start-up failure | `FATAL: JWT_SECRET ...` | Missing or too short signing key | Restore the secret from the vault |
| Start-up failure | `[webhook] refusing to start: ...` | Encrypted webhook secrets but no `WEBHOOK_SECRET_ENCRYPTION_KEY` (or plaintext rows left) | Restore the key — do **not** "fix" it by clearing the table |
| Schema drift | `GORM AutoMigrate Warning: ...` | AutoMigrate could not apply a change | Run the SQL migrations (`22-migrations.md`), investigate |
| Webhook backlog | `[webhook] retry worker: failed to fetch pending retries` | The worker cannot read its queue | Check PostgreSQL; retries resume on their own |
| Webhook delivery | `[webhook] refusing to deliver endpoint=...` | Secret could not be decrypted/signed | Check the encryption key; the attempt is a dead letter |
| Webhook persistence | `[webhook] failed to persist delivery record ...` | Delivery result lost | Check PostgreSQL disk/connection limits |
| OIDC keys | `[OIDC] Generated RSA key for application ...` | A signing key was created on demand | Expected once per app; repeated lines mean the key is not persisted |
| Session expiry | `[SessionGroup] ...` | Keyspace listener or fallback scanner status | If scanning is the only mode, expect up to `SESSION_GROUP_EXPIRY_SCAN_INTERVAL` delay |
| Login storms | `423`/`429` in the access log | Brute-force protection or rate limiting tripped | See §3, "Login storm" |

There is no separate access log line format: Gin writes request logs, and the
`http_requests_total` metric is the reliable source for rates.

---

## 3. Triage

### Database is down

1. `psql "$DATABASE_URL" -c 'select 1'` from a host in the same network.
2. `/health` reports `database: down` with the driver error.
3. While the database is down the API still answers `503` on `/health` and `500` on
   data paths; logins fail, so users see errors rather than being logged out.
4. Restore the database ([Backups](23-backups.md)) and restart the API only if it
   exited (it does `log.Fatalf` on boot, not at runtime).

### Redis is down

Redis holds sessions, refresh tokens, blacklist entries, 2FA temporary codes and
rate-limit counters. Consequences:

- Access tokens keep validating (JWT is stateless), but logout and refresh fail.
- Rate limiting uses `RATE_LIMIT_REDIS_FAILURE_MODE=fallback` by default, so it continues
  with per-instance in-memory counters and limits are no longer global. Set
  `RATE_LIMIT_REDIS_FAILURE_MODE=fail_closed` to return `503` on affected limiter checks
  instead of weakening shared throttling; `fail_closed` is a deliberate availability
  tradeoff for sensitive auth traffic. Check `rate_limit_redis_errors_total` and
  `rate_limit_fallbacks_total` while Redis is degraded.
- Social login, organisation SSO, the SAML IdP, admin sessions and admin step-up always fail closed with
  `503` + `Retry-After`; `RATE_LIMIT_REDIS_FAILURE_MODE` does not change that. See
  [Redis state and replay protection in HA](32-federation-operations-runbook.md#redis-state-and-replay-protection-in-ha).
- `/health` reports `redis: down` and answers `503`.

Restart Redis; users may need to log in again. Do not point the API at a different
Redis database index without expecting every session to disappear.

### Half-applied migration

Symptom: the API boots but a query fails with `column ... does not exist`, or
AutoMigrate warns at startup.

```bash
make migrate-status-tracked     # what the database believes was applied
make migrate-list               # what is on disk
```

Apply the missing file with `make migrate-up`, or use the rollback file that shipped
with the migration if it must come out. Never edit a migration that has run in
production; add a corrective one ([Migrations](22-migrations.md)).

### SMTP is failing

- `/health` shows `smtp: down` (only when a global SMTP host is configured).
- Registration still succeeds; the verification mail is not delivered.
- With no SMTP at all the API logs the message and the account stays unverified —
  that is the development fallback, not a production mode.

Check the per-app `EmailServerConfig` in the admin GUI (*Applications → Email*), then
the provider status. Resend verification for a user from the GUI or
`POST /resend-verification`.

### Webhook backlog or dead letters

Start with the gauges — no SQL needed: `webhook_pending_retries` is the live backlog and
`webhook_dead_letters_total{reason}` counts what will never be retried again. Use the
queries below for a per-endpoint breakdown when the gauges say something is wrong.

```sql
-- pending retries (the worker will pick these up)
SELECT count(*) FROM webhook_deliveries
WHERE success = false AND dead_letter = false AND next_retry_at IS NOT NULL;

-- permanently failed attempts
SELECT endpoint_id, event_type, count(*)
FROM webhook_deliveries
WHERE success = false AND dead_letter = true
GROUP BY 1, 2 ORDER BY 3 DESC;
```

The retry worker polls every 30 s and processes at most 100 deliveries per tick. Due rows
are leased atomically (`claimed_by`/`claimed_until`) before scheduling the next attempt, so
multiple API instances do not normally schedule the same retry; a crashed worker's lease
expires and another replica can reclaim it. The lease guards scheduling, not the HTTP
delivery itself: deliveries remain at-least-once, so receivers must be idempotent.
`webhook_retry_claims_total` and `webhook_retry_claim_contention_total` show claimed work
and ticks where other workers held due rows. A backlog larger than the batch drains at
100 per 30 s; scale by running the API on more instances (each runs a worker).

When the receiver is fixed, replay from the GUI (*Webhooks → Deliveries → Retry all
failed*) or `POST /admin/webhooks/{id}/redeliver-failed`. Each replay starts a fresh
retry budget and writes a `WEBHOOK_REDELIVERED` activity-log entry with the operator.

A delivery error containing `blocked webhook URL` or `webhook target IP is not allowed`
means the endpoint targets a loopback/private/link-local/CGNAT/metadata address or a
redirect. Update the endpoint to a public receiver; only allow a trusted internal receiver
by setting `WEBHOOK_ALLOW_PRIVATE_HOSTS` to its exact host/port and never allowlist cloud
metadata endpoints. Redirects are always refused.

### OIDC/JWKS failures

Relying parties fetch `/.well-known/jwks.json`. If signing keys are missing the
provider generates one on first use (`[OIDC] Generated RSA key`) and persists it. A
restored database without the `oidc_*` key rows invalidates every issued ID token —
relying parties must re-authenticate.

After a rotation the JWKS lists two keys: the new one and the previous one under its old
kid until `oidc_previous_key_retire_at` (at least one ID-token lifetime). A relying party
that reports "unknown kid" is one that has not refetched the JWKS; it must allow the
fetch, usually by refreshing on an unknown kid. If the previous key disappeared too early
(ID tokens fail with an unknown key) a restore of the database does not bring the private
key back — use the new key and expect re-authentication.

### Who changed this configuration?

Every successful admin mutation (GUI or admin API) is an `ADMIN_ACTION` entry in the
activity log: the entry carries the admin username (or `admin-api`), the action as
`METHOD <route template>` (for example `PUT /gui/applications/:id`), the concrete target
path, the application id, `via` and the response status. Filter the Logs page by event type
`ADMIN_ACTION`; the detail modal shows the fields. Reads, failed requests, previews and
test sends are not recorded, and request bodies (with secrets) never are. If a change is
not in the log, it did not go through an authenticated admin route — check the API logs for
`[webhook]`/OIDC lines or the database directly.

### Login storm / brute force

Expect `423 Locked` for locked accounts and `429 Too Many Requests` per IP. Limits and
lockout windows are listed in [`SECURITY.md`](https://github.com/gjovanovicst/golang-auth-api/blob/main/SECURITY.md).
Unlock an account in the admin GUI (*Users → Unlock*) rather than restarting the API;
the counter lives in Redis.

### AI assistant is unavailable or misbehaving

The assistant is optional and never blocks the GUI or public auth endpoints. Check the
reason shown in the assistant panel and **Settings → AI Provider**:

- `AI_ENABLED=false` (environment) overrides the DB toggle; provider/model/key must be set
  and **Test connection** must pass. A stored-key decryption error means the webhook keyring
  no longer has the matching key version — re-enter the provider key (see secret rotation).
- Provider 429/5xx/timeouts fail closed: the panel shows an error, the GUI stays usable. Check
  provider status/quota; a local Ollama/LM Studio endpoint can be used instead.
- `AI_RATE_LIMIT_PER_MINUTE`, `AI_DAILY_TOKEN_LIMIT` and `AI_MAX_STEPS` can refuse a turn;
  the panel shows a rate-limit/limit error and the usage summary shows token totals.
- If the assistant appears to attempt unexpected mutations: disable it immediately (toggle or
  `AI_ENABLED=false`), inspect `ADMIN_ACTION` entries with `via=ai-assistant` (below), and let
  pending actions expire after 10 minutes. Nothing executes without an explicit admin
  confirmation; write tools never mutate during a model turn.

The full controls and tool catalog are in [Admin AI assistant](27-admin-assistant.md) and
[SECURITY.md](https://github.com/gjovanovicst/golang-auth-api/blob/main/SECURITY.md).

---

## 4. Secret rotation

| Secret | Where it lives | Rotate by | Effect |
|---|---|---|---|
| `JWT_SECRET` | environment | new value + rolling restart | **Every access and refresh token becomes invalid**; all users log in again |
| `WEBHOOK_SECRET_ENCRYPTION_KEY` | environment | see below | Existing endpoint secrets become unreadable |
| SMTP password | per-app `EmailServerConfig` (GUI) | edit and save | Next send uses the new credentials |
| OIDC client secret | bcrypt hash in the database | issue a new secret for the client, update the client | Old secret stops working immediately |
| Admin API key | `ADMIN_API_KEY` env, or DB-backed keys | rotate in the GUI / replace the env value | Old key rejected on the next request |
| Admin GUI password | bcrypt hash in `admin_accounts` | `make setup-admin` (interactive overwrite) | No effect on user sessions |
| AI provider API key | encrypted `ai_settings` row or `AI_API_KEY` env | Settings → AI Provider re-save/clear, or replace env and restart | Old provider key stops working; assistant unavailable until a valid key is configured |

### Rotating `JWT_SECRET`

There is one signing key and no key ID, so rotation is a hard cut: generate a new
secret (32+ bytes), update the secret store, restart every instance, and expect a
logout wave. Announce it. Do not keep the old value "for compatibility" — the API
reads a single variable.

### Rotating the AI provider API key

1. If the key is suspected compromised, disable the assistant first (**Settings → AI
   Provider** toggle or `AI_ENABLED=false`) so no new provider requests are made; the GUI and
   public auth endpoints keep working.
2. If `AI_API_KEY` is set in the environment, replace it and restart every API instance
   (environment overrides the stored setting). Otherwise open **Settings → AI Provider**,
   enter the new key and save; leave the field empty to keep the stored key, or tick remove to
   clear it. The key is write-only and encrypted with the webhook keyring.
3. Run **Test connection** and send one assistant message. Re-enable the assistant only after
   the test succeeds.
4. Rotate the provider key in the provider console and revoke the old key after the restart/
   save; review the usage summary and `via=ai-assistant` audit entries for the exposure window.
   The provider key is never included in audit entries, tool results or conversation rows.

If the webhook encryption keyring itself is rotating, run `reencrypt-ai` before removing
`WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS` (see the keyring rotation section above).

### Rotating `WEBHOOK_SECRET_ENCRYPTION_KEY`

The service loads two keys at most: the **current** one, which encrypts, and the
**previous** one, which decrypts rows whose `secret_key_version` is older. Rotation is a
four-step deploy with no downtime:

1. Generate a key: `openssl rand -base64 32`.
2. Set `WEBHOOK_SECRET_ENCRYPTION_KEY` to the new value and
   `WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION=2` (or the next number). Keep the old key in
   `WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS` with `..._PREVIOUS_VERSION=1`, then restart.
   New and rotated endpoint secrets are written as version 2; rows still on version 1
   decrypt with the previous key.
3. Re-encrypt the stored rows. Dry run first, then apply:

   ```bash
   go run ./cmd/reencrypt-webhooks -dry-run
   make reencrypt-webhooks
   ```

   The tool decrypts and verifies every secret before writing it and is idempotent — a
   second run reports `migrated: 0`. It only needs the database, not Redis.
4. Remove `..._PREVIOUS` and `..._PREVIOUS_VERSION` and restart. From here only the new
   key is known; if any row were left on the old version, startup now fails fast instead
   of delivering payloads it cannot sign.

Do not drop the previous key before step 3 finishes: rows on version 1 would become
unreadable. There is no need to touch endpoint secrets themselves — receivers keep the
same `whsec_…` value, only the encryption at rest changes.

The AI assistant provider keys (`ai_settings` deployment key and every
`organization_ai_settings` BYO key) use the same keyring. The webhook tool does not migrate
those rows; use the AI keyring rotation tool while the previous key is still configured:

```bash
go run ./cmd/reencrypt-ai -dry-run
make reencrypt-ai
```

It migrates both deployment and organisation keys, verifies each round-trip before writing,
and is idempotent. Run it before removing `..._PREVIOUS`. If the old key is removed first, the
AI pages report that stored keys cannot be decrypted and the assistant/org provider stays
unavailable until the keys are re-entered.

OIDC client secrets of organisation SSO providers, the signing keys of application SAML IdPs and the
credentials of outbound SCIM targets need the separate `reencrypt-sso` command. Run it before removing
`..._PREVIOUS`, otherwise organisation SSO, every SAML IdP application and every SCIM target stop working:

```bash
go run ./cmd/reencrypt-sso -dry-run
make reencrypt-sso
```

### Rotating per-app SMTP and OIDC credentials

Both are per application, so rotation is scoped: update the app's configuration, then
send a test mail / authorize a test client. No restart needed for SMTP; a new OIDC
secret takes effect on the next token request.

### Rotating the OIDC signing key

The provider signs ID tokens with one RSA key per application. A rotation publishes the
new public key **next to** the old one, so tokens already issued keep verifying until they
expire:

1. Rotate on the application: **OIDC Clients → Rotate key** (pick the application) or
   `POST /admin/oidc/apps/{id}/signing-key/rotate` with the admin key. The response gives
   the new `kid` and `previous_key_retire_at`.
2. Verify `/.well-known/jwks.json` for that application lists the new key (new `kid`)
   together with the previous key. The previous key keeps the `kid` it was published
   under (the application UUID before the first rotation).
3. Wait until `previous_key_retire_at` has passed — it is one ID-token lifetime
   (`oidc_id_token_ttl`, else `OIDC_ID_TOKEN_EXPIRATION_MINUTES`, else 1 hour) after the
   rotation. Nothing must be done to retire the old key: it is omitted from the JWKS as
   soon as the deadline is in the past, on the next read.
4. Confirm the JWKS now contains only the new key. Relying parties that cache JWKS should
   fetch it on an unknown `kid` — that is the normal path during the window.

There is no downtime and no restart. Rotating again is safe: the current key becomes the
previous one, and the retirement deadline is recalculated. Running it twice in a row
within one token lifetime replaces the previous key — wait one token lifetime between
rotations if you rely on the old key still being published.

---

## 5. Restore drill

Run this once per quarter against a scratch instance, never production. Prerequisites:
PostgreSQL client tools matching the server's major version (`pg_dump`, `pg_restore`,
`psql`) and a Redis the scratch API can reach — the API exits at boot when Redis is down,
which is easy to mistake for a broken restore. Record the dump age and measured duration
against the [RPO/RTO targets](23-backups.md#recovery-objectives-rpo-rto).

For a repeatable database-only restore plus row-count evidence, run
`make restore-drill DUMP=backups/auth_db_….dump` (see [Backups](23-backups.md#restore-drill)).
It creates a disposable scratch DB and drops it automatically; then start the API against
that database/Redis and do the checks below. The manual commands are:

1. **Take a dump** of production ([Backups](23-backups.md)):
   `pg_dump -Fc -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$DB_NAME" -f auth_$(date +%F).dump`.
2. **Restore into a fresh database** — do not reuse an existing one:
   `createdb "$SCRATCH_NAME"` then
   `pg_restore -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$SCRATCH_NAME" --no-owner --no-privileges auth_$(date +%F).dump`.
   Compare row counts (`users`, `admin_accounts`, `applications`) with the source before
   starting anything; a restore that "worked" with half the rows is the failure mode this
   step exists to catch.
3. **Start the API** against the scratch database (and a scratch Redis) and wait for
   `Server starting on port …` plus `/health` → `200 healthy`.
4. **Verify**, in this order:
   - `/health` → `200` with `database: up` and `redis: up`;
   - **admin GUI login**. The production password is not part of a drill, so recreate the
     admin account in the scratch copy (`go run ./cmd/setup -username … -password …`) and
     log in with that — it still proves the schema, the bcrypt hashes and the GUI work;
   - an admin API read (`GET /admin/email-servers`) with the admin key;
   - **webhook secret round-trip**: create a test endpoint, rotate its secret, then check
     the row is `secret = ''` and `secret_enc` is populated — this proves
     `WEBHOOK_SECRET_ENCRYPTION_KEY` matches the restored ciphertext;
   - **`make e2e`** with `BASE_URL` pointing at the scratch instance. The lifecycle test
     registers a user, enrols TOTP, rotates a refresh token and logs out, so it covers the
     "login with 2FA" check deterministically instead of depending on remembered
     credentials.
5. **Destroy** the scratch database, the scratch Redis data and the dump.

| Drill date | Restored from | Duration | Result | Notes |
|---|---|---|---|---|
| 2026-12-11 | `auth_db` dev dump, 73 KB (`pg_dump -Fc`) | 44 s | **pass** | 2 users / 1 admin / 1 application restored; admin recreated in the scratch copy (production password unknown); `make e2e` lifecycle passed in 2.9 s; webhook create/rotate/delete ok, row `secret=''`, `secret_enc` set, key version 1 |

---

## 6. Capacity notes

- **PostgreSQL**: connection pool limits are configurable: `DB_MAX_OPEN_CONNS`,
  `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME_MINUTES`,
  `DB_CONN_MAX_IDLE_TIME_MINUTES`. Empty or 0 keeps Go's defaults (unlimited open, two
  idle); an invalid value stops startup, and the effective values are logged as
  `[database] connection pool: ...`. Starting points for one instance: 25 open, 5 idle,
  30 min lifetime, 10 min idle time. With PgBouncer in front keep `DB_MAX_OPEN_CONNS` at
  or below its pool size, and remember that every replica multiplies the total. Watch
  `db_connections_in_use` against the configured cap.
- **Redis**: sessions, refresh tokens, blacklist, rate-limit counters and 2FA codes.
  Losing it logs everyone out; it needs memory, not durability. `maxmemory-policy
  noeviction` is the safe choice — eviction of session keys is an outage.
- **Webhook worker**: one goroutine per instance, 30 s tick, 100 deliveries per tick.
  Retry budgets are per endpoint (default 5 attempts, exponential backoff capped at one
  hour), so a long outage produces a burst of retries rather than an immediate flood.
- **Rate limiting**: fixed windows per endpoint and per IP, overridable per application
  (GUI → Applications → Rate Limits); see `SECURITY.md`. When Redis is unavailable the
  default `RATE_LIMIT_REDIS_FAILURE_MODE=fallback` uses per-instance memory (effective
  limits multiply by the instance count); `fail_closed` rejects affected checks with
  `503` instead.
- **Email**: sending is synchronous per request path that triggers it (registration,
  reset, 2FA). A slow SMTP server slows those endpoints; keep the SMTP timeout short.
- **DSN/ARF mailbox reader**: one goroutine polls every application with the reader
  enabled every `EMAIL_DSN_POLL_INTERVAL_MINUTES` (default 5) in `EMAIL_DSN_MAILBOX`
  (default `INBOX`). It fetches unseen messages (up to 2 MiB each), stores the events and
  only then marks them seen; messages are never deleted, so give the mailbox its own
  retention rule. IMAP password decryption needs `WEBHOOK_SECRET_ENCRYPTION_KEY`; Maildir
  paths do not. Failures are logged and retried on the next tick.
- **Activity logs**: rows expire through `expires_at`; the cleanup worker (guarded by
  `LOG_CLEANUP_ENABLED` / `LOG_CLEANUP_INTERVAL`) deletes what expired. Retention is
  resolved per row: application override (`applications.audit_retention_days`), then the
  global preset (`AUDIT_RETENTION_DAYS` in `system_settings`), then the severity defaults
  (`LOG_RETENTION_*`). The global preset and per-application overrides are edited in the
  GUI (Logs page and application form); saving one rewrites `expires_at` for its scope.
- **Breached-password screening** (off by default per application): registration and
  password changes call `api.pwnedpasswords.com` over HTTPS with the first five hex
  characters of the candidate's SHA-1 (k-anonymity); responses are cached in-process for
  15 minutes and failures fail open with a log line. Needs outbound HTTPS when enabled;
  see [Admin GUI](25-admin-gui.md).

---

## 7. On-call checklist

1. `/health` with `X-App-ID` — which component is down?
2. `/metrics` — error rate, latency, `db_connections_in_use`, `active_sessions_total`.
3. Logs — the lines from §2, newest first.
4. Database reachable? Redis reachable? SMTP configured for the affected app?
5. Recent deploy or migration? Compare with [Upgrades](24-upgrades.md), which has the
   rollback steps.
6. Webhook backlog: dead letters for the affected endpoint?
7. Record what you saw and what you did in the incident ticket; if a runbook step was
   wrong, fix this page in the same week.

## 8. AI assistant incident checklist

Use when the assistant is suspected of leaking data, making unexpected changes, or spending
unusually (the assistant is admin-GUI-only; public auth endpoints are unaffected).

1. **Disable** — turn off **Settings → AI Provider** or set `AI_ENABLED=false` and restart.
   This stops provider calls while the GUI/public API keep working.
2. **Audit** — in the Logs page filter event type `ADMIN_ACTION` and inspect entries with
   `via=ai-assistant` (action `ai:<tool>`, `confirmed=true`, target/app/organisation, args
   hash and summary). Do not expect request bodies or secrets: they are never stored.
   Equivalent SQL for a direct check:

   ```sql
   SELECT timestamp, details->>'admin' AS admin, details->>'action' AS action,
          details->>'target' AS target, details->>'confirmed' AS confirmed
   FROM activity_logs
   WHERE event_type = 'ADMIN_ACTION' AND details->>'via' = 'ai-assistant'
   ORDER BY timestamp DESC LIMIT 100;
   ```

3. **Pending actions** — no mutation occurs before confirmation. Pending cards disappear and
   expire after 10 minutes; if a card is still in the open panel, press **Cancel**. Do not
   share the action id; confirmation also requires the same admin session and CSRF token.
4. **Provider key** — rotate the provider API key as above; revoke the old key at the
   provider and review provider-side logs/billing for the exposure window. If the provider
   received sensitive data, treat it as a third-party incident per your data policy.
5. **Credentials** — if an unexpected confirmed action touched credentials or configuration,
   rotate/disable the affected SMTP, OIDC, webhook, API-key or admin credentials and review
   the changes in `ADMIN_ACTION` entries.
6. **Conversations** — delete affected conversations from **AI Assistant → History → Delete**
   (per-admin, per-organisation) and rely on `AI_CONVERSATION_RETENTION_DAYS` (default 30)
   for the rest. Stored messages never contain provider keys or tool secrets by design; still
   review any sensitive operator text that was typed into a prompt.
7. **Cost** — review the panel usage summary (30-day/today tokens), the provider bill and
   `AI_DAILY_TOKEN_LIMIT`; tighten `AI_RATE_LIMIT_PER_MINUTE`, `AI_MAX_STEPS` or
   `AI_MAX_OUTPUT_TOKENS` if needed.
8. Record the incident, timeline and whether the assistant was re-enabled in the ticket.
