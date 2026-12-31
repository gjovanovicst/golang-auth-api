# Reliability verification and failure drills

This page defines the fast automated evidence that runs with the normal test suite and
the scheduled soak/failure drills that require an isolated stack. It complements the
[operations runbook](26-runbook.md), the
[capacity/SLO/incident recovery guide](35-capacity-slo-runbooks.md) and the
[v2.4 reliability design](../../design/v2.4-reliability-scale.md).

## Fast CI evidence

The existing CI jobs already carry the reliability regression tests. Run the focused
commands locally before changing these areas:

| Check | Command | What it proves |
|---|---|---|
| Lifecycle/drain | `go test ./cmd/api -run TestServeListenerDrainsInFlightRequests -count=1` | `SIGTERM` stops accepting, readiness hook runs, in-flight HTTP finishes before shutdown |
| Rate-limit failure policy | `go test ./internal/middleware -run TestRateLimitRedisUnavailablePolicy -count=1` | Redis errors use `fallback` or return `503` under `fail_closed` |
| Webhook claim/lease | `DB_HOST=… go test ./internal/webhook -run TestClaimPendingRetriesLeasesDueRows -count=1` | atomic claims, owner-scoped release, lease expiry and rollback |
| Load smoke | `go test -tags e2e ./test/e2e -run '^TestLoadSmoke$' -count=1` | authenticated profile/activity/session reads complete within the p95 budget with no 5xx |

`TestLoadSmoke` is part of the E2E package, so the normal `make e2e`/E2E Smoke job runs
it automatically. It registers and verifies one synthetic user, logs in once and sends a
bounded burst of authenticated reads across `/profile`, `/activity-logs`, `/sessions` and
`/activity-logs/event-types`. It never uses real credentials.

### Load smoke knobs and budgets

| Env | Default | Meaning |
|---|---|---|
| `LOAD_REQUESTS` | `80` | total authenticated requests |
| `LOAD_WORKERS` | `8` | concurrent workers (clamped to the request count) |
| `LOAD_P95_BUDGET_MS` | `2000` | fail when p95 exceeds this many milliseconds |

The fast smoke intentionally checks latency and 5xx integrity, not a full auth mix. The
scheduled soak below covers the wider flow mix.

## Scheduled soak

Run on an isolated staging stack, never production, with synthetic users:

1. Use a staging-sized copy of the target topology (API replicas, PostgreSQL and Redis).
2. Apply the load in stages: warm-up, expected peak, then 5–10× expected peak for
   15–30 minutes.
3. Exercise the flow mix: login/refresh, email verification, 2FA, OIDC authorize/token,
   enterprise SSO where test IdPs are available, activity-log reads, and webhook delivery
   to a local receiver. Do not use hosted production IdPs or real email recipients.
4. Record p95/p99 latency, error rate, DB pool use, Redis errors/fallbacks, webhook
   backlog and worker claims/contention for each stage.
5. Stop the run if error rate or latency breaches the agreed SLO for more than five
   minutes; capture logs and metrics before tear-down.

Suggested starting budgets: **0 unexpected 5xx**, API p95 under your SLO agreement,
webhook retry backlog draining within two poller intervals when receivers are healthy,
and no unbounded DB connection wait.

## Failure-injection drills

Run these only in an isolated staging environment and always restore the stack before
the next drill. Verify the recovery path, not just the failure:

| Scenario | How to inject | Expected evidence |
|---|---|---|
| Graceful shutdown | send `SIGTERM` to one API instance while it holds an in-flight request | `/readyz` flips to `503`/`draining`, the request completes, webhook worker/deliveries drain within `SHUTDOWN_TIMEOUT_SECONDS`, instance exits cleanly |
| Redis outage | stop/block Redis for a bounded window | `/readyz` reports not ready; `/health` names Redis; rate-limit metrics show errors plus fallback checks (default) or `503` fail-closed; sessions are lost after recovery and users re-login |
| PostgreSQL restart/failover | restart the primary or trigger the managed failover | not ready while DB is down; existing API process recovers without a restart; DB pool metrics return to normal; no silent 5xx-only loop |
| SMTP timeout | point the test app at an unreachable SMTP endpoint | `/health` reports SMTP down; `/readyz` remains governed by DB/Redis; email-triggering requests fail visibly, not silently |
| Webhook backlog/slow receiver | use a local receiver that delays or returns 5xx; keep the API under load | retries follow endpoint policy; one worker owns a due row at a time; claims release/reclaim; pending gauge and contention metric are observable |
| Rate-limit degradation | repeat the Redis outage while hitting rate-limited routes | normal `fallback` keeps per-instance protection; `fail_closed` returns `503` and increments the fail-closed metric |
| DB pool saturation | set `DB_MAX_OPEN_CONNS` and `DB_POOL_BACKPRESSURE_MODE=reject`, then drive concurrent DB-backed requests past the threshold | `503` + `Retry-After` appears, probes/metrics stay reachable, `db_pool_backpressure_rejections_total` rises; recovery ends rejections |
| Backup/recovery | run the [restore drill](26-runbook.md) against the latest staging dump | scratch restore, row counts, API checks and measured RPO/RTO evidence |

Record each drill in a table (mirroring the restore-drill log in the runbook):

| Date | Scenario | Build/commit | Result | Key metrics/logs | Follow-up owner |
|---|---|---|---|---|---|
| YYYY-MM-DD | Redis outage | `abc1234` | pass/fail | `rate_limit_redis_errors_total=…`, `/readyz=503` | … |

## Safety rules

- Use only synthetic data and test IdPs; never point drills at production or real users.
- Keep drills in an isolated database, Redis and dump/scratch directory; clean up
  scratch resources and test webhook receivers after the run.
- Do not run destructive migrations or delete production claims/logs while testing.
- Treat a drill that could not observe or recover a dependency as a failure; write the
  follow-up and repeat after the fix.
