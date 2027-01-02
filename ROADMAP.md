# Roadmap

What the project ships, what is planned next, and how work is prioritised.
This is a direction, not a contract — scope can change with security and
compatibility work taking precedence.

## Principles

1. **Security before features.** Anything that weakens the auth path is fixed or
   reverted, even if it delays the roadmap.
2. **Compatible within a major version.** Additive changes are preferred;
   breaking changes are documented in `docs/BREAKING_CHANGES.md` and announced a
   minor version ahead.
3. **Documented or it does not exist.** Every endpoint, environment variable and
   admin screen is documented in `docs/` and, from v1.0.0 on, on the public site.
4. **Small, reviewable changes.** One PR = one concern; `main` stays releasable.

## Status legend

| Symbol | Meaning |
|---|---|
| ✅ | Shipped |
| 🚧 | In progress |
| 📋 | Planned |
| 💡 | Under consideration — needs a decision |

## v1.0.0 — Stabilization

The first public release. The product surface is complete; the focus is on
distribution, documentation and repeatable operations.

**Shipped**

- ✅ Password auth: registration, login, refresh-token rotation, logout, JWT
  blacklisting
- ✅ Email verification, password reset, password policies per application
  (length, complexity, history, max age)
- ✅ Social login: Google, Facebook, GitHub, with account linking and merge flow
- ✅ 2FA: TOTP, email, SMS, backup email, passkeys; recovery codes and trusted
  devices
- ✅ SMS recovery fallback (one-time code when the primary factor is unavailable)
- ✅ Magic-link login and passwordless passkeys
- ✅ Multi-tenancy: tenants → applications → users, per-app branding and settings
- ✅ RBAC: roles, permissions, per-app assignments
- ✅ Admin GUI (HTMX) for tenants, applications, users, roles, email templates,
  webhooks, sessions, settings and monitoring
- ✅ OIDC provider (discovery, authorize, token, userinfo, JWKS, revocation) and
  SSO session groups with cross-app logout
- ✅ Webhooks, activity logs with anomaly detection, session management
- ✅ Swagger/OpenAPI generation, Docker and compose deployment

**Delivered after 1.0.0** (tracked as remaining at the 1.0.0 cut, finished in 1.1.0)

- ✅ Public documentation site: user guide (integrate + deploy tracks) and API
  reference built from the OpenAPI spec — <https://gjovanovicst.github.io/golang-auth-api/>
- ✅ Release automation: signed multi-arch images, binaries with checksums,
  SBOM, release notes per tag (`docs/release-process.md`); tags v1.0.0, v1.1.0, v1.2.0 and
  v1.3.0 published
- ✅ Quality gates: `make check` aggregate, OpenAPI drift check, end-to-end smoke
  test, coverage threshold
- ✅ Operations docs: runbook, upgrade guide, backup/restore procedure

## v1.1 — Integrations

**Shipped in v1.1.0 (2026-12-10)**: SDKs, Postman collection, webhook delivery hardening
and email deliverability.

- ✅ SDK/sample clients (Go, TypeScript) and a Postman/Insomnia collection
- ✅ Webhook delivery hardening: retry policy UI, dead-letter inspection, HMAC
  signature helpers in docs
- ✅ Email deliverability: bounce handling, per-app sender verification guidance

SCIM 2.0 provisioning moved to v2.0 — it depends on the tenancy model there.

## v1.2 — Production hardening

**Shipped in v1.2.0 (2026-12-23)** — [release notes](https://github.com/gjovanovicst/golang-auth-api/releases/tag/v1.2.0).
Shipped in v1.1: the SDKs, the Postman collection, webhook secret encryption, retry
policies, delivery filters, the email suppression list and sender verification. v1.2 was
about the controls an operator needs once the product is in production. Everything here
ships in the same MIT-licensed build — there is no paid tier and no feature gating; the
theme names the audience, not the licence.

- ✅ Per-application rate-limit policies ([#54](https://github.com/gjovanovicst/golang-auth-api/issues/54))
- ✅ Webhook encryption-key rotation with a versioned keyring ([#55](https://github.com/gjovanovicst/golang-auth-api/issues/55))
- ✅ Delivery and abuse metrics for webhooks, email and rate limiting ([#56](https://github.com/gjovanovicst/golang-auth-api/issues/56))
- ✅ Audit retention presets and per-application retention ([#57](https://github.com/gjovanovicst/golang-auth-api/issues/57))
- ✅ OIDC client metadata import/export and key rotation runbook ([#58](https://github.com/gjovanovicst/golang-auth-api/issues/58))
- ✅ Password policy presets (NIST, PCI-DSS) ([#59](https://github.com/gjovanovicst/golang-auth-api/issues/59))
- ✅ ID-token verification in the Go and TypeScript SDKs ([#60](https://github.com/gjovanovicst/golang-auth-api/issues/60))
- ✅ Restore drill executed and recorded ([#61](https://github.com/gjovanovicst/golang-auth-api/issues/61))
- ✅ Email bounce/complaint ingestion from providers ([#49](https://github.com/gjovanovicst/golang-auth-api/issues/49));
  the self-hosted DSN/IMAP reader is a v1.3 follow-up ([#72](https://github.com/gjovanovicst/golang-auth-api/issues/72))

The roadmap's earlier "audit log export" item was already delivered (admin and user
export endpoints plus the GUI export), so v1.2 kept only the retention half.

## v1.3 — Lifecycle and reliability

**Shipped in v1.3.0 (2026-12-24)** — [release notes](https://github.com/gjovanovicst/golang-auth-api/releases/tag/v1.3.0).
Shipped in v1.2.0: per-application policies, key rotation, delivery metrics, retention,
OIDC metadata transfer and signing-key rotation, password presets, SDK ID-token
verification, provider bounce ingestion and the restore drill. v1.3 was the follow-through
those controls made visible: bounce handling for self-hosted mail, breached-password
screening, database pool limits, an audit trail for admin actions and a self-service data
export. Everything here ships in the same MIT-licensed build — there is no paid tier and
no feature gating.

- ✅ Self-hosted SMTP DSN/IMAP bounce reader ([#72](https://github.com/gjovanovicst/golang-auth-api/issues/72))
- ✅ Breached-password screening with HIBP k-anonymity ([#74](https://github.com/gjovanovicst/golang-auth-api/issues/74))
- ✅ Configurable database connection pool limits ([#75](https://github.com/gjovanovicst/golang-auth-api/issues/75))
- ✅ Admin action audit trail in the activity log ([#76](https://github.com/gjovanovicst/golang-auth-api/issues/76))
- ✅ Self-service user data export ([#77](https://github.com/gjovanovicst/golang-auth-api/issues/77))

Also shipped in v1.3.0: the application form was reorganized into six tabs (General,
Authentication, Security, Email, Branding, Advanced), and the v1.2 `email_bounce_events`
table was added to the startup AutoMigrate list.

## v2.0 — Platform and intelligence

**Shipped in v2.0.0 (2026-12-27)** — [release notes](https://github.com/gjovanovicst/golang-auth-api/releases/tag/v2.0.0).
Design record: [docs/design/v2-tenancy.md](docs/design/v2-tenancy.md).

v2.0 is allowed to break: the tenancy schema changes and the meaning of `app_id` with it.
Alongside that, the admin GUI gets an optional AI assistant that answers questions about
the API and performs admin work through confirmed, audited actions. Everything here ships
in the same MIT-licensed build — there is no paid tier and no feature gating.

### Tenancy and provisioning

- ✅ **Organisation/team model above tenants** — design the hierarchy and v2.0 compatibility
  plan ([#87](https://github.com/gjovanovicst/golang-auth-api/issues/87);
  [design record](docs/design/v2-tenancy.md)); implement organisations, teams and
  org-scoped admin access
  ([#88](https://github.com/gjovanovicst/golang-auth-api/issues/88)) — **breaking**.
- ✅ **SCIM 2.0 Users and Groups provisioning**
  ([#89](https://github.com/gjovanovicst/golang-auth-api/issues/89)).

### Admin AI assistant

- ✅ **Provider configuration** — OpenAI-compatible (OpenAI, Azure OpenAI, OpenRouter,
  Ollama/LM Studio) and Anthropic; API key encrypted with the webhook keyring; test
  connection; env fallback ([#90](https://github.com/gjovanovicst/golang-auth-api/issues/90)).
- ✅ **Assistant chat** — streaming panel on every admin page with page context,
  conversations and retention ([#91](https://github.com/gjovanovicst/golang-auth-api/issues/91)).
- ✅ **Read-only tools** — docs/OpenAPI search and redacted admin-data queries
  ([#92](https://github.com/gjovanovicst/golang-auth-api/issues/92)).
- ✅ **Confirmed write actions** — create/update/delete through the same validation and
  permissions as the GUI, human confirmation, one `ADMIN_ACTION` per executed mutation;
  secrets stay human-only ([#93](https://github.com/gjovanovicst/golang-auth-api/issues/93)).
- ✅ **Safety, privacy and cost controls** — prompt-injection defences, redaction, rate and
  token limits, kill switch, retention
  ([#94](https://github.com/gjovanovicst/golang-auth-api/issues/94)).
- ✅ **Tests and docs** ([#95](https://github.com/gjovanovicst/golang-auth-api/issues/95),
  [#96](https://github.com/gjovanovicst/golang-auth-api/issues/96)).

The AI assistant is additive and could ship in a minor release; it is grouped into v2.0
with the breaking tenancy work rather than opened as a separate milestone. The design
issue decides whether a `/v2` API surface is needed for the tenancy change.

## v2.1 — Enterprise Federation

**Shipped in v2.1.0 (2026-12-28)** — [release notes](docs/releases/v2.1.0.md).
Milestone [`v2.1.0 — Enterprise Federation`](https://github.com/gjovanovicst/golang-auth-api/milestone/6).
Design record: [docs/design/v2.1-federation.md](docs/design/v2.1-federation.md).
This is an additive release: no breaking token, schema or endpoint changes.

v2.0 made organisations the identity boundary and added SCIM inbound provisioning. v2.1
adds the enterprise identity layer that customers expect on top of it: upstream OIDC and
SAML 2.0 SSO per organisation, domain verification and JIT provisioning, an organisation
SSO policy with a break-glass admin path, and completion of the documented SCIM/admin API
gaps.

### Enterprise federation

- ✅ **OIDC upstream federation per organisation** — configure an external OIDC IdP,
  state/nonce/PKCE login, discovery/JWKS validation, JIT/linking and provider tests
  ([#133](https://github.com/gjovanovicst/golang-auth-api/issues/133)).
- ✅ **SAML 2.0 service-provider federation per organisation** — metadata import/export,
  signed-assertion validation, replay/clock-skew protection, key rollover and JIT
  ([#134](https://github.com/gjovanovicst/golang-auth-api/issues/134)).
- ✅ **Organisation SSO policy, domain verification and break-glass** — DNS-verified
  domains, org/app enforcement, owner GUI/admin API and safe recovery
  ([#135](https://github.com/gjovanovicst/golang-auth-api/issues/135)).

### Enterprise provisioning and administration

- ✅ **SCIM 2.0 completion** — query/search/optimistic-locking subset, clearer role/team
  mapping semantics and deprovisioning coverage
  ([#136](https://github.com/gjovanovicst/golang-auth-api/issues/136)).
- ✅ **Owner-managed admin memberships** — remove the v2.0 admin API super-admin gap while
  retaining last-owner and privilege-escalation guards
  ([#137](https://github.com/gjovanovicst/golang-auth-api/issues/137)).
- ✅ **Federation security matrix, SDKs and runbook** — cross-cutting E2E/security tests,
  operator docs and SDK/OpenAPI updates
  ([#138](https://github.com/gjovanovicst/golang-auth-api/issues/138)).

Design begins with [#132](https://github.com/gjovanovicst/golang-auth-api/issues/132);
SAML IdP-for-apps and admin GUI SSO are explicitly out of scope for v2.1.

## v2.2 — AI Operations

**Shipped in v2.2.0 (2026-12-29)** — Milestone
[`v2.2.0 — AI Operations`](https://github.com/gjovanovicst/golang-auth-api/milestone/7),
target 2027-06-30. Design record:
[docs/design/v2.2-ai-operations.md](docs/design/v2.2-ai-operations.md)
(issue [#150](https://github.com/gjovanovicst/golang-auth-api/issues/150)). Release notes:
[docs/releases/v2.2.0.md](docs/releases/v2.2.0.md).

v2.2 keeps the assistant admin-only and adds per-organisation AI provider configuration
(BYO keys or deployment-default fallback), token budgets and usage reporting, organisation
roles for AI operations, safer read-only federation/SCIM/AI diagnostics and key rotation.
Public/end-user chat is explicitly deferred.

### Organisation AI operations

- ✅ **Organisation AI settings, API and GUI** — migration `20261239`, owner-level
  provider/BYO/budget settings, write-only key encryption and `/gui/ai-operations`
  ([#152](https://github.com/gjovanovicst/golang-auth-api/issues/152)).
- ✅ **Per-organisation provider resolution and BYO fallback** — global kill, org
  enable/disable, default fallback, fail-closed BYO and `AI_ALLOW_ORG_PROVIDER_CONFIG` lock
  ([#153](https://github.com/gjovanovicst/golang-auth-api/issues/153)).
- ✅ **Token budgets, usage accounting and reporting** — UTC daily/monthly budgets,
  warning/per-admin limits, provider/model/estimated usage, usage API and GUI
  ([#154](https://github.com/gjovanovicst/golang-auth-api/issues/154)).
- ✅ **`reencrypt-ai` keyring rotation** — deployment and organisation AI keys with dry-run
  and round-trip verification ([#155](https://github.com/gjovanovicst/golang-auth-api/issues/155)).
- ✅ **Read-only AI operations diagnostics** — safe SSO/SCIM/AI status tools and recorded
  SCIM failure summaries ([#156](https://github.com/gjovanovicst/golang-auth-api/issues/156)).
- ✅ **Security matrix, SDK/docs and release notes** — offline verification map, AI
  operations runbook, refreshed artefacts and release notes
  ([#157](https://github.com/gjovanovicst/golang-auth-api/issues/157)).

## v2.3 — SDKs & Developer Experience

**Shipped in v2.3.0 (2026-12-29)** — Milestone
[`v2.3.0 — SDKs & Developer Experience`](https://github.com/gjovanovicst/golang-auth-api/milestone/8),
target 2027-09-30. Release notes:
[docs/releases/v2.3.0.md](docs/releases/v2.3.0.md). Design record:
[docs/design/v2.3-sdk-experience.md](docs/design/v2.3-sdk-experience.md)
(issue [#165](https://github.com/gjovanovicst/golang-auth-api/issues/165)).

v2.3 closes the gap between the public API and the downloadable clients, releases the
Go, TypeScript and Python SDKs as independently versioned packages (0.1.0), adds
contract/E2E coverage and introduces Python as the first additional language. The server
runtime/API is unchanged from v2.2.0. Admin/SCIM/AI clients remain backend-only and are
not part of the public browser SDKs.

- ✅ **SDK parity audit and tiering** — audit Go/TS coverage against the public API, define
  Tier A/B/C/D surfaces and map every gap to an implementation issue.
- ✅ **Go/TS public self-service and federation parity** — SSO discovery/start/exchange,
  profile/social/session/activity/2FA methods and webhook HMAC helper.
- ✅ **SDK packaging and release automation** — published the TypeScript and Python
  packages, versioned/tagged the Go submodule and documented compatibility.
- ✅ **Shared contract tests** — fixture/OpenAPI drift checks and live API E2E scenarios.
- ✅ **Python client** — `gj-auth-api-client` public API client, sync first, typed models,
  PyPI packaging and docs.
- ✅ **Docs, examples and compatibility matrix** — updated Go/TS guides and a new Python
  SDK guide.

## v2.4 — Reliability & Scale

**Shipped in v2.4.0 (2026-12-31)** — Milestone
[`v2.4.0 — Reliability & Scale`](https://github.com/gjovanovicst/golang-auth-api/milestone/9),
target 2027-12-31. Release notes:
[docs/releases/v2.4.0.md](docs/releases/v2.4.0.md). Design record:
[docs/design/v2.4-reliability-scale.md](docs/design/v2.4-reliability-scale.md)
(issue [#186](https://github.com/gjovanovicst/golang-auth-api/issues/186)).

v2.4 hardens the server for multi-instance production operation without adding new auth
features: observable SLOs, explicit lifecycle/readiness, safe webhook worker claims,
rate-limit failure policy, migration/recovery drills and repeatable load/failure tests.

- ✅ **Observability and lifecycle** — `/livez`/`/readyz`, bounded shutdown/drain,
  request/dependency/worker metrics and operational correlation guidance.
- ✅ **Webhook claim/lease and worker drain** — atomic due-row claims, lease expiry,
  shutdown release/reclaim and contention metrics.
- ✅ **Rate-limit and HA failure policy** — shared Redis semantics, explicit fallback/
  fail-closed behavior and multi-instance assumptions.
- ✅ **Migrations, backup and recovery** — expand/contract policy, RPO/RTO and restore/
  migration drills.
- ✅ **Load and failure verification** — repeatable load smoke and Redis/Postgres/email/
  webhook failure injection guidance with budgets.
- ✅ **Operator docs** — capacity, dashboards/alerts, incident recovery and release checklist.

## v2.5 — SDK 0.2 & Admin Clients

**Shipped in SDK 0.2.0 (2027-01-01)** — Milestone
[`v2.5.0 — SDK 0.2 & Admin Clients`](https://github.com/gjovanovicst/golang-auth-api/milestone/10),
target 2028-03-31. Design record:
[docs/design/v2.5-sdk-admin-clients.md](docs/design/v2.5-sdk-admin-clients.md)
(issue [#203](https://github.com/gjovanovicst/golang-auth-api/issues/203)). Release notes:
[docs/releases/sdk-v0.2.0.md](docs/releases/sdk-v0.2.0.md).

v2.5 follows the 0.1.0 SDK line with public SDK 0.2.0 parity, an async Python client, a
backend-only Go admin/SCIM client and a tokenless npm trusted-publishing migration. Admin
and SCIM credentials stay out of browser SDKs; Java/.NET remain demand-gated.

- ✅ **Public SDK 0.2 parity** — magic-link request/verify and passkey list/rename/delete
  in Go, TypeScript and Python with shared contract/parity coverage.
- ✅ **Async Python client** — additive `gj_auth_api.asyncio` entry point with coordinated
  refresh and tests.
- ✅ **Go admin/SCIM client** — backend-only `authadmin` package with a scoped initial
  admin surface and SCIM Users/Groups/discovery client.
- ✅ **npm trusted publishing** — OIDC trusted publishing published 0.2.0 with provenance;
  the legacy GitHub secret is removed and revoking the remaining granular npm token is
  tracked in #209.
- ✅ **Docs and release gates** — SDK guides, compatibility/release policy, security
  boundaries, contract fixture and SDK v0.2.0 release notes.

## v2.6 — Enterprise Identity Completion

**Shipped in v2.6.0 (2027-01-01)** — Milestone
[`v2.6.0 — Enterprise Identity Completion`](https://github.com/gjovanovicst/golang-auth-api/milestone/11).
Design issue: [#219](https://github.com/gjovanovicst/golang-auth-api/issues/219). Design
record: [docs/design/v2.6-enterprise-identity.md](docs/design/v2.6-enterprise-identity.md). Release notes:
[docs/releases/v2.6.0.md](docs/releases/v2.6.0.md).

v2.6 closes the federation-facing follow-ups from v2.1 without changing existing user,
admin, token or webhook contracts. SCIM outbound provisioning, IdP-asserted entitlements,
SCIM Bulk/attribute selection and remaining admin SDK methods are explicitly deferred to
a v2.7 candidate.

- ✅ **SAML 2.0 IdP-for-applications** — per-app signing keys, SP registrations, metadata,
  SP-initiated SSO/SLO, assertion security and key rotation.
- ✅ **Admin GUI SSO** — existing-admin linking to organisation IdPs, no admin JIT, local
  2FA preservation and break-glass login.
- ✅ **Federation hardening** — per-organisation SSO branding, step-up verification for
  sensitive admin GUI actions and fail-closed Redis state/replay in HA.
- ✅ **Security and release gates** — federation security matrix, disposable IdP tests,
  migrations/rollback and operator/release documentation.

## v2.7 — Provisioning & Admin Clients

**Planned** — Milestone
[`v2.7.0 — Provisioning & Admin Clients`](https://github.com/gjovanovicst/golang-auth-api/milestone/12).
The design ([#238](https://github.com/gjovanovicst/golang-auth-api/issues/238)) is reviewed before any new feature starts;
see [docs/design/v2.7-provisioning.md](docs/design/v2.7-provisioning.md):

- SCIM outbound provisioning ([#239](https://github.com/gjovanovicst/golang-auth-api/issues/239), [#240](https://github.com/gjovanovicst/golang-auth-api/issues/240));
- SCIM attribute selection and Bulk ([#241](https://github.com/gjovanovicst/golang-auth-api/issues/241));
- application roles from IdP groups ([#242](https://github.com/gjovanovicst/golang-auth-api/issues/242));
- IdP-initiated SAML and logout towards an upstream IdP, as far as the design approves them
  ([#243](https://github.com/gjovanovicst/golang-auth-api/issues/243));
- remaining admin API in the Go admin client ([#244](https://github.com/gjovanovicst/golang-auth-api/issues/244));
- security matrix and release gates ([#248](https://github.com/gjovanovicst/golang-auth-api/issues/248)).

Three fixes from the milestone ([#245](https://github.com/gjovanovicst/golang-auth-api/issues/245), [#246](https://github.com/gjovanovicst/golang-auth-api/issues/246), [#247](https://github.com/gjovanovicst/golang-auth-api/issues/247)) shipped early in
v2.6.1.

## Patch releases

Security and correctness fixes ship as patch releases from `release/x.y` branches
using the `backport/x.y` label on the merged PR. Patch releases never contain new
features and are always documented in `CHANGELOG.md`.

- v2.1.1 (2026-12-29) — security patch for webhook outbound target validation; see the
  [security advisory](https://github.com/gjovanovicst/golang-auth-api/security/advisories/GHSA-68jq-25gv-cx4j).
- v2.6.1 (2027-01-02) — social login state during a Redis outage, admin magic link from webmail and
  duplicate SSO provider names; see the [release notes](docs/releases/v2.6.1.md). Tagged from `main`,
  which held only these fixes since v2.6.0.

## How work is tracked

- Bugs and feature requests use the issue forms in `.github/ISSUE_TEMPLATE/`.
- Labels: `area:*` (where), `p0`–`p2` (priority), `triage` → `ready` (groomed),
  `breaking`, `backport/x.y`, `skip-changelog`.
- **Milestones are releases.** One milestone per version, named `vX.Y.Z — Theme`, with
  `due_on` set to the planned tag date. The latest is
  [`v2.7.0 — Provisioning & Admin Clients`](https://github.com/gjovanovicst/golang-auth-api/milestone/12).
- Every PR closes its issue (`Closes #N`), so the milestone burn-down is the release
  status. A milestone closes only at 100% and after `docs/releases/vX.Y.Z.md` exists.
- `CHANGELOG.md` entries cite the issue they close. The section is drafted from the
  milestone with `pwsh scripts/milestone-changelog.ps1 -Milestone "vX.Y.Z — Theme"` and
  then edited by hand.
- A change lands only through a PR that passes `Test`, `Build`, `Security Scan`
  and the `changelog` check.
