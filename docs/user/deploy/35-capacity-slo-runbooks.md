# Capacity, SLOs and incident recovery

This guide turns the v2.4 reliability work into operating targets: how to size the
service, which objectives and alerts to agree, and how to recover each dependency. Use it
with the [operations runbook](26-runbook.md) (symptom-to-action) and the
[reliability verification guide](34-reliability-verification.md) (load/failure drills).
The design is in [v2.4 reliability design](../../design/v2.4-reliability-scale.md).

## Capacity model

The API is stateless apart from PostgreSQL and Redis. Run at least two API replicas behind
a load balancer; use `/livez` for restart probes and `/readyz` for traffic.

| Component | Scaling signal | Starting point | Notes |
|---|---|---|---|
| API replicas | CPU, request rate and p95 latency | 2 replicas minimum | Rolling restarts are safe; readiness flips before drain. |
| PostgreSQL | CPU, pool use ratio, slow queries | `DB_MAX_OPEN_CONNS=25`, `DB_MAX_IDLE_CONNS=5` per instance | `replicas × max_open` must stay below the server's connection budget; keep headroom for migrations/admin work. With PgBouncer keep the per-app pool at or below its pool size. |
| Redis | memory and ops/second | One shared instance/HA pair | Sessions, refresh tokens, blacklists, 2FA codes and rate-limit counters. Use `maxmemory-policy noeviction`; losing Redis logs users out. |
| Webhook workers | `webhook_pending_retries`, claim contention | One worker per API replica; 100 due rows per 30 s tick | Claims are leased for 2 minutes; expired leases are reclaimable. Receivers remain at-least-once/idempotent. |
| Rate limiting | Redis error/fallback rate | Shared Redis counters | Default `RATE_LIMIT_REDIS_FAILURE_MODE=fallback` protects each instance; `fail_closed` rejects affected checks with `503`. |
| Email/SMTP | send latency and failure ratio | Per-app SMTP configuration | Sends can be synchronous on registration/reset/2FA paths; keep SMTP timeouts short. |

Every replica also runs background cleanup/notification/session-expiry work and one
webhook worker. Size those against the same CPU/DB budget; they are not a separate tier.
The authoritative pool and cache variables are in
[configuration](20-configuration.md).

When `DB_MAX_OPEN_CONNS` is set, enable the optional saturation guard with
`DB_POOL_BACKPRESSURE_MODE=reject` (default `off`) so requests above
`DB_POOL_BACKPRESSURE_THRESHOLD_PERCENT` of the cap receive `503` + `Retry-After` instead of
queueing. The guard never rejects `/livez`, `/readyz`, `/health` or `/metrics`, and has no
effect while the pool is unlimited.

## SLO baseline

These are **starting objectives to agree per deployment**, not a guarantee. Measure them
from Prometheus and external probes; revise after your own load and failure drills.

| Objective | Measurement | Starting target | Notes |
|---|---|---|---|
| API availability | External `/readyz` probe plus non-probe 5xx ratio | 99.9% monthly (43m 12s error budget) | Exclude planned maintenance windows and deliberate failure drills. |
| API latency | p95 `http_request_duration_seconds` for normal auth/profile reads | ≤ 1 s | Export/bulk/email-triggering paths may be slower; track separately. |
| Readiness correctness | `/readyz` returns 200 only with DB, configured Redis and not draining | 99.9% of probes | A `503` for drain or a named dependency is correct, not a 200-only availability metric. |
| Webhook backlog | `webhook_pending_retries` when receiver is healthy | Drains within two poll intervals (~60 s) | No dead-letter growth without an operator action. |
| DB pressure | `db_connections_in_use / clamp_min(db_connections_max, 1)` when `DB_MAX_OPEN_CONNS` is set, plus `db_pool_backpressure_rejections_total` | < 80% sustained | Backpressure rejections should be rare and explainable; see `DB_POOL_BACKPRESSURE_MODE`. |
| Redis degradation visibility | `rate_limit_redis_errors_total`, fallback/fail-closed counters | No unexplained errors; policy is explicit | Fallback is per-instance; `fail_closed` returns `503` on affected checks. |

The `webhook_pending_retries` gauge is a count, not an age. Use it with
`webhook_delivery_latency_seconds`, the delivery log and the scheduled failure drills to
detect a stuck queue.

## Alert starting points

Adjust thresholds for your traffic and alert routing. Every label used here is already
bounded (`method`, `path`, `status_code`, `limiter`, `outcome`, `reason`).

| Alert | Example signal | Meaning |
|---|---|---|
| API high 5xx | `sum(rate(http_requests_total{status_code=~"5.."}[5m])) / sum(rate(http_requests_total[5m])) > 0.02` for 10m | Serving errors beyond the error budget; inspect DB, Redis and recent deploy. |
| API latency | `histogram_quantile(0.95, sum by (le, path) (rate(http_request_duration_seconds_bucket[5m]))) > 1` for 10m | Dependency latency, CPU saturation or a slow path. |
| Instance not ready | External `/readyz` fails for 2m | Dependency outage or a failed drain/restart; check `/livez` and `/readyz`. |
| DB pool pressure | `db_connections_in_use / clamp_min(db_connections_max, 1) > 0.8 and db_connections_max > 0` for 10m | Pool saturation or a connection leak; check replicas × pool math. |
| DB backpressure rejections | `increase(db_pool_backpressure_rejections_total[5m]) > 0` | The guard is shedding requests; confirm the pool cap, replica count and database health. |
| Redis rate-limit errors | `rate(rate_limit_redis_errors_total[5m]) > 0` for 5m | Redis is unavailable/unhealthy; check fallback vs fail-closed metrics. |
| Fail-closed rejections | `increase(rate_limit_fail_closed_rejections_total[5m]) > 0` | Auth traffic is being rejected because Redis is down under `fail_closed`. |
| SSO/admin state store errors | `sum by (store) (increase(shared_state_errors_total[5m])) > 0` | Redis is failing; SSO/SAML sign-ins and admin GUI requests are refused with `503` until it recovers. |
| SAML replay | `increase(shared_state_rejections_total{reason="replayed"}[15m]) > 0` | A SAML request or assertion was presented twice; check the SAML audit events. |
| Webhook backlog | `webhook_pending_retries > 100` for 10m | Receivers are down/slow or workers need scaling. |
| Webhook dead letters | `increase(webhook_dead_letters_total[15m]) > 0` | An event will not retry; investigate and replay from the GUI if appropriate. |
| Claim contention | `rate(webhook_retry_claim_contention_total[15m]) > 0` | Due work exceeds the current claim batch/worker capacity. |
| Drain stuck | `server_draining == 1` for longer than `SHUTDOWN_TIMEOUT_SECONDS + 60s` | Shutdown is not completing; inspect in-flight requests, workers and process logs. |

## Incident recovery

### API not ready or draining

1. Check `/livez` (process) and `/readyz` (DB/Redis/drain) separately.
2. `/readyz` = `draining` is expected during a rolling restart; wait for the instance to
   exit within `SHUTDOWN_TIMEOUT_SECONDS` before sending traffic elsewhere.
3. If `livez` fails, the process/runner is unhealthy; if `readyz` fails while `livez` is
   healthy, follow the PostgreSQL or Redis section below.
4. Do not remove an instance from rotation with a restart if it is only draining; let the
   bounded shutdown finish, then replace it if it does not exit.

### Redis outage or degraded rate limiting

- Sessions, refresh tokens and 2FA temporary state live in Redis; users may need to sign in
  again. Do not restore a stale Redis snapshot after a PostgreSQL restore.
- The default `RATE_LIMIT_REDIS_FAILURE_MODE=fallback` serves per-instance counters, so
  effective limits multiply by replica count. With `fail_closed`, affected limiter checks
  return `503` until Redis returns.
- Watch `rate_limit_redis_errors_total`, `rate_limit_fallbacks_total`,
  `rate_limit_fail_closed_rejections_total`, `/readyz` and `/health`.
- Restart Redis, confirm `/readyz` returns 200 and monitor login success/failure metrics.
  If the observed fallback rate is unacceptable for an attack window, switch to
  `fail_closed` and restart the instances deliberately.

### PostgreSQL outage or pool saturation

- `/readyz` returns 503 and data/health paths show `database: down` during an outage.
- On a pool saturation alarm, compare `db_connections_in_use` with
  `db_connections_max` / the configured cap, check
  `db_pool_backpressure_rejections_total`, and verify that
  `replicas × DB_MAX_OPEN_CONNS` fits the server budget. Prefer PgBouncer and bounded pool
  values over racing more replicas.
- With `DB_POOL_BACKPRESSURE_MODE=reject`, saturation returns `503` + `Retry-After` for
  non-probe routes; if it is `off`, requests wait for a connection and only the client/
  request timeout applies. Fix capacity or reduce load before disabling the guard.
- For a failed primary, use the managed failover or restore the backup; confirm
  `schema_migrations` and core row counts before returning traffic.
- See [Backups](23-backups.md) for RPO/RTO, restore evidence and the scratch restore drill;
  after a destructive migration follow the [expand/contract policy](22-migrations.md#expand-contract-policy).

### Webhook backlog, stale claims and dead letters

- Check `webhook_pending_retries`, `webhook_dead_letters_total`,
  `webhook_retry_claims_total` and `webhook_retry_claim_contention_total`.
- Retry rows are leased atomically (`claimed_by`, `claimed_until`) for 2 minutes. A dead
  worker's lease expires and is reclaimable; a live worker must not be manually stripped
  of its claim.
- Inspect stuck rows by endpoint and `next_retry_at`; fix the receiver, then use the admin
  retry/redeliver action. Do not delete delivery history or dead letters as a shortcut.
- Each replica processes at most 100 due rows per 30 s tick. Add replicas for receiver
  throughput only after checking claim contention and DB load.

### Coordinated rollback or downgrade

1. Take the failing deployment out of traffic and let its bounded drain finish; confirm
   `server_draining` and readiness state.
2. Roll back the image/binary for a code regression. For a migration that changed data or
   removed a shape, restore the verified pre-migration backup and previous binary instead.
3. Follow [upgrades](24-upgrades.md) for the deploy order and
   [Backups](23-backups.md) for restore evidence; never edit an applied migration or
   force-push a release tag.
4. After recovery, compare error/latency/backlog metrics for one evaluation window before
   restoring normal traffic.

## Release and upgrade gates

Before a server release, confirm the reliability gates from
[release-process](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/release-process.md):

- [ ] `make check`, `make e2e` (includes `TestLoadSmoke`), SDK checks and the OpenAPI drift
      job are green.
- [ ] Lifecycle/drain, rate-limit failure policy and webhook claim tests were reviewed;
      migration inventory has a rollback sibling for every forward migration.
- [ ] A recent restore drill met the [RPO/RTO targets](23-backups.md#recovery-objectives-rpo-rto)
      and its evidence is recorded.
- [ ] Dashboards/alerts exist for the new metrics and the on-call runbook matches the
      release's failure modes.
- [ ] Rollback/forward-fix plan is written for any destructive/dependent migration; the
      previous image tag remains pinned.
