# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Outbound SCIM targets ([#239](https://github.com/gjovanovicst/golang-auth-api/issues/239))** — organisation owners and super-admins can store external SCIM 2.0 servers in the admin GUI and API: user scope, teams, an encrypted write-only bearer credential, connection test and `make reencrypt-sso` support. Only public HTTPS addresses are accepted, except for hosts in the new `SCIM_ALLOW_PRIVATE_HOSTS`. Migration `20261244`. Sending users follows in [#240](https://github.com/gjovanovicst/golang-auth-api/issues/240).

### Fixed
- **Return after step-up authentication ([#239](https://github.com/gjovanovicst/golang-auth-api/issues/239))** — after confirming the password, the admin returns to the page where the action started. Before, actions inside a page led to a page fragment or a `404`.

## [2.6.1] - 2027-01-02

### Security
- **Social login state fails closed ([#245](https://github.com/gjovanovicst/golang-auth-api/issues/245))** — Google, Facebook and GitHub login and account linking no longer accept a state kept in process memory when Redis is unavailable, so one state works at most once across all API instances. During an outage, start and callback return `503` with `Retry-After`; an unused state still works after recovery. Failures are counted under the `social_login` store label.

### Fixed
- **Admin magic link opened from webmail ([#246](https://github.com/gjovanovicst/golang-auth-api/issues/246))** — the sign-in succeeded, but the browser withheld the `SameSite=Strict` session cookie and the admin saw the login page again. The link now continues through a page of our own, as admin SSO does.
- **Duplicate SSO provider name ([#247](https://github.com/gjovanovicst/golang-auth-api/issues/247))** — creating or renaming an OIDC or SAML provider to a name already used in the same organisation now returns `409` with a clear message instead of `500`.

## [2.6.0] - 2027-01-01

### Added
- **SAML IdP foundation ([#221](https://github.com/gjovanovicst/golang-auth-api/issues/221))** — app-scoped SAML IdP config, encrypted signing-key rotation, SP metadata import/validation, multiple SP registrations, public IdP metadata endpoint and admin API/GUI.
- **Admin GUI SSO with organisation IdPs ([#223](https://github.com/gjovanovicst/golang-auth-api/issues/223))** — explicit `admin_external_identities` links keyed by immutable provider subject, verified-domain provider discovery, OIDC/SAML state/nonce/PKCE callbacks, local admin 2FA preservation, super-admin/membership guards, generic failures, link enable/disable/unlink from My Account, Redis-backed SSO 2FA origin tracking, admin SSO audit events, rate limits, tests and operator documentation.
- **SAML IdP SP-initiated SSO and SLO ([#222](https://github.com/gjovanovicst/golang-auth-api/issues/222))** — registered-SP AuthnRequest validation, browser login/2FA/passkey completion, signed audience/recipient-scoped assertions, Redis request/assertion replay protection, signed SLO responses, generic eligibility errors, SAML_IDP_SSO/SAML_IDP_SLO audit events, test-SP coverage and operator docs.
- **Per-organisation SSO login branding ([#224](https://github.com/gjovanovicst/golang-auth-api/issues/224))** — validated display name, public HTTPS logo URL and hex colour tokens with safe organisation-name/deployment-theme fallbacks; organisation-scoped admin API/GUI CRUD, branding on public SSO provider discovery and the admin SSO login page, additive migration `20261243` and operator documentation.
- **Admin step-up authentication ([#225](https://github.com/gjovanovicst/golang-auth-api/issues/225))** — Redis-backed 10-minute markers bound to the admin session, local password plus enabled 2FA re-authentication flow/page, step-up enforcement for organisation-admin roles, SSO provider/domain/key and admin SSO link mutations, audit events, logout cleanup, `ADMIN_STEP_UP_ENABLED` rollback switch, tests and operator matrix documentation.
- **Fail-closed SSO/SAML state and replay in HA ([#226](https://github.com/gjovanovicst/golang-auth-api/issues/226))** — SSO/SAML login state, exchange codes, replay records, admin sessions and step-up markers use shared Redis only, with bounded operations and a retryable `503` + `Retry-After` during an outage instead of `400` or an admin sign-out; `shared_state_errors_total`/`shared_state_rejections_total` metrics, secret-free logs and audit reasons, cross-instance replay and mid-flow outage tests, HA requirements and migration-free rollout/rollback documentation.
- **v2.6 security matrix and release gates ([#227](https://github.com/gjovanovicst/golang-auth-api/issues/227))** — [security matrix](docs/features/ENTERPRISE_IDENTITY_SECURITY_MATRIX.md) for the SAML IdP, admin SSO, step-up and shared state; E2E admin SSO tests with a fake organisation IdP (OIDC and SAML); tests for stale AuthnRequests, untrusted logout requests, configuration disabled mid-login and wrongly bound signed assertions; `reencrypt-sso` also migrates SAML IdP signing keys; rotation, upgrade and rollback docs and [v2.6.0 release notes](docs/releases/v2.6.0.md).

### Fixed
- **Admin GUI pages that did not open ([#236](https://github.com/gjovanovicst/golang-auth-api/pull/236))** — a menu click did nothing when the page was disabled (OIDC Clients without `OIDC_ENABLED=true`) or not allowed for the admin's role. These pages now open inside the normal layout and explain why they are not available.
- **Admin GUI SSO in browsers ([#227](https://github.com/gjovanovicst/golang-auth-api/issues/227))** — the GUI Content-Security-Policy blocked the redirect to the IdP, and the `SameSite=Strict` session cookie was withheld after the callback; both steps now go through a page of our own. The branding logo is allowed on the SSO page.
- **SAML IdP login page in browsers ([#227](https://github.com/gjovanovicst/golang-auth-api/issues/227))** — `/saml/idp/` pages had the API Content-Security-Policy, which blocked their script and styles.
- **SAML messages from other sites ([#227](https://github.com/gjovanovicst/golang-auth-api/issues/227))** — the CORS origin list rejected the browser `POST` to the upstream SAML ACS (since 2.1.0) and to the SAML IdP SSO/SLO endpoints with `403`.
- **SAML client address ([#227](https://github.com/gjovanovicst/golang-auth-api/issues/227))** — assertions are no longer refused when the IdP and the API see different client addresses, and the SAML IdP no longer writes the address of a proxy into assertions.
- **Admin SSO PostgreSQL domain discovery** — verified-domain lookup now scans the `organization_id` as text before UUID parsing, so discovery works against PostgreSQL as well as the in-memory test store.

## [2.5.0] - 2027-01-01

### Added
- **SDK 0.2.0 and backend admin clients ([milestone v2.5.0](https://github.com/gjovanovicst/golang-auth-api/milestone/10))** — Go, TypeScript and Python SDK 0.2.0 with magic-link/passkey parity and async Python, backend-only Go admin and SCIM clients, npm OIDC trusted publishing, compatibility documentation and release/contract gates. This server release aligns the Auth API version with the SDK line; server code, HTTP API and schema are unchanged from 2.4.0. SDK packages remain independently tagged under `sdk/<lang>/v0.2.0`; see [SDK 0.2.0 release notes](docs/releases/sdk-v0.2.0.md).

## [SDK 0.2.0] - 2027-01-01

### Added
- **SDK 0.2.0 release documentation and gates ([#210](https://github.com/gjovanovicst/golang-auth-api/issues/210))** — source versions and User-Agents moved to 0.2.0, release target v2.4.0, SDK v0.2.0 release notes, compatibility/security boundary matrix and npm OIDC post-publish cleanup gates; Go, npm and PyPI 0.2.0 packages released.
- **npm OIDC trusted publishing ([#209](https://github.com/gjovanovicst/golang-auth-api/issues/209))** — release workflow uses Node 24/npm-checked trusted publishing, setup-node v7 (removing v6's dummy token fallback), no `NODE_AUTH_TOKEN`, and explicit provenance; documented npm Trusted Publisher settings and published 0.2.0 with provenance after the Trusted Publisher was configured. The legacy `NPM_TOKEN` GitHub secret is removed; revoking the remaining granular npm token is tracked in #209.
- **Go SCIM 2.0 client ([#208](https://github.com/gjovanovicst/golang-auth-api/issues/208))** — backend-only `sdk/go/authadmin/scim` client for SCIM discovery, Users/Groups list/search/get/create/replace/patch/delete, SCIM payload/filter/pagination helpers, optional `If-Match`, safe error decoding and token redaction; Bulk is explicitly deferred and documented.
- **Go backend admin client ([#207](https://github.com/gjovanovicst/golang-auth-api/issues/207))** — backend-only `sdk/go/authadmin` client for organisation CRUD/admin membership, team CRUD/members/role grants, user export/import/memberships/trusted-device revoke, SCIM token lifecycle and webhook endpoint/delivery/redelivery helpers; optional `X-Organization-ID`, secret-safe errors, route-inventory/unit/live-contract tests with a disposable organisation.
- **Async Python client ([#206](https://github.com/gjovanovicst/golang-auth-api/issues/206))** — additive `gj_auth_api.asyncio.AsyncAuthClient` using `httpx.AsyncClient`, the full I/O method surface, shared models/errors/OIDC helpers, coalesced concurrent refresh and asyncio tests; synchronous `AuthClient` remains unchanged.
- **SDK 0.2 magic-link and passkey management parity ([#205](https://github.com/gjovanovicst/golang-auth-api/issues/205))** — Go/TypeScript/Python `requestMagicLink`/`verifyMagicLink` and passkey list/rename/delete methods, typed passkey models, unit tests, parity manifest entries, live-contract passkey list + magic-link verify tokens, and SDK guide/matrix updates.

## [2.4.0] - 2026-12-31

### Added
- **Database pool saturation and backpressure ([#197](https://github.com/gjovanovicst/golang-auth-api/issues/197))** — optional `DB_POOL_BACKPRESSURE_MODE=reject` returns `503` + `Retry-After` at a configurable percentage of `DB_MAX_OPEN_CONNS`, with `db_pool_backpressure_rejections_total` and `db_connections_max` metrics; probes, health and metrics endpoints remain reachable, invalid settings fail startup, and default `off` preserves existing behavior.
- **Capacity, SLO and incident recovery runbooks ([#193](https://github.com/gjovanovicst/golang-auth-api/issues/193))** — capacity model/worksheet, baseline SLOs and Prometheus alert starting points for API/DB/Redis/webhooks, dependency recovery procedures, and release/upgrade reliability gates; linked from the operations runbook and release-process checklist.
- **Load smoke and reliability verification guide ([#192](https://github.com/gjovanovicst/golang-auth-api/issues/192))** — `TestLoadSmoke` authenticated burst across profile/activity/session reads with configurable request/worker/p95 budgets, wired into the E2E package/CI job; documented scheduled soak and Redis/PostgreSQL/SMTP/webhook/shutdown failure drills with evidence template and safety rules.
- **Expand/contract migration policy and recovery drills ([#191](https://github.com/gjovanovicst/golang-auth-api/issues/191))** — documented expand/contract deployment sequence and destructive-change checklist; baseline RPO/RTO targets and restore evidence template; `scripts/restore_drill.sh`/`make restore-drill` for disposable scratch restores; `make migration-inventory` CI check enforcing rollback siblings; missing `20260309` seed rollback added; upgrade/runbook links updated.
- **Explicit rate-limit Redis failure policy ([#190](https://github.com/gjovanovicst/golang-auth-api/issues/190))** — `RATE_LIMIT_REDIS_FAILURE_MODE` (`fallback` default, `fail_closed` returns 503 instead of silently using per-instance counters), validation at startup, Redis-error/fallback/fail-closed metrics, and runbook/security documentation.
- **Webhook retry claim/lease and worker coordination ([#189](https://github.com/gjovanovicst/golang-auth-api/issues/189))** — additive `webhook_deliveries.claimed_by`/`claimed_until` lease (migration `20261240`), atomic `FOR UPDATE SKIP LOCKED` claims, owner-scoped release, expired-lease reclaim and contention metrics; retry workers now skip rows held by another replica and transient endpoint lookup failures release the claim instead of dropping the retry.
- **Lifecycle, readiness and graceful drain ([#188](https://github.com/gjovanovicst/golang-auth-api/issues/188))** — explicit `http.Server` signal shutdown with `SHUTDOWN_TIMEOUT_SECONDS` (default 30), public `/livez` and `/readyz` probes (no app id; readiness reflects DB/Redis and drain), `server_draining`/`http_requests_in_flight` metrics, and bounded webhook worker/delivery drain with wait tracking; `/health` remains compatible.

## [2.3.0] - 2026-12-29

### Added
- **SDK parity and compatibility documentation ([#167](https://github.com/gjovanovicst/golang-auth-api/issues/167))** — Go/TypeScript/Python Tier A/B/C/D support matrix, version/target policy, browser/backend boundaries, documented 0.1.0 gaps (magic link, passkey management), verification gates and links from all SDK guides.
- **SDK browser helpers for social start and passkeys ([#173](https://github.com/gjovanovicst/golang-auth-api/issues/173))** — TypeScript `socialLoginUrl`, conversion/serialization-aware `passkeyLogin`, `passkey2FALogin` and `passkeyRegister`, exported WebAuthn types, mocked-browser tests, docs; Go/Python browser-boundary notes. No private keys or admin credentials in browser helpers.
- **Python public API client ([#172](https://github.com/gjovanovicst/golang-auth-api/issues/172))** — `gj-auth-api-client` (`gj_auth_api`) synchronous Python 3.10+ SDK with typed models, pluggable token store, refresh-once 401 handling, OIDC/ID-token verification, SSO, profile/social/session, 2FA/phone/trusted devices, activity logs/export, webhook HMAC helpers, unit/contract tests, docs and package/release wiring.
- **SDK release packaging and workflow ([#171](https://github.com/gjovanovicst/golang-auth-api/issues/171))** — TypeScript package is publish-ready (public, declarations/source maps, repository metadata), Go module release policy and independent semver/compatibility table documented, and a tag-gated SDK release workflow verifies Go tags and publishes npm with provenance.
- **SDK live contract harness and parity manifest ([#168](https://github.com/gjovanovicst/golang-auth-api/issues/168))** — shared Go/TS fixture generated by a tagged E2E helper, live contract suites against the running API, a method-parity manifest/script, a CI `SDK Contract` job with PostgreSQL/Redis/API, and runner documentation.
- **SDK activity-log parity ([#170](https://github.com/gjovanovicst/golang-auth-api/issues/170))** — Go/TS list/filter/get/event-types helpers plus JSON and CSV export with truncation-header semantics and typed filters/pagination.
- **SDK 2FA, phone and trusted-device parity ([#177](https://github.com/gjovanovicst/golang-auth-api/issues/177))** — recovery-code and alternate 2FA enablement, backup-email/phone management, trusted-device list/revoke and a source-compatible disable-2FA fix that sends the required code.
- **SDK profile, social and session parity ([#175](https://github.com/gjovanovicst/golang-auth-api/issues/175))** — Go/TS profile update/email/password/initial-password/delete, social-account list/unlink and session list/revoke helpers with typed DTOs, token cleanup on account deletion, tests and SDK docs.
- **SDK enterprise SSO and webhook helpers ([#169](https://github.com/gjovanovicst/golang-auth-api/issues/169))** — Go and TypeScript helpers for SSO provider discovery, start URL construction and browser-bound `sso_code` exchange (with explicit cookie/jar support), plus constant-time HMAC-SHA256 webhook payload sign/verify helpers and docs/tests.

### Fixed
- **Roadmap v2.0 status** — mark the shipped v2.0 tenancy, SCIM and admin AI assistant roadmap items as complete and remove stale design-blocked wording.

## [2.2.0] - 2026-12-29

### Security
- **Webhook outbound destination validation** — webhook URLs now require public `http`/`https` targets, reject embedded credentials/localhost/loopback/private/link-local/CGNAT/metadata addresses at registration and delivery, validate every DNS result in `DialContext`, refuse redirects and ignore proxy environment settings. Existing stored endpoints are revalidated and dead-lettered when blocked; explicit self-hosted internal receivers use exact `WEBHOOK_ALLOW_PRIVATE_HOSTS` entries.

### Added
- **v2.2 AI operations verification, SDKs and release notes ([#157](https://github.com/gjovanovicst/golang-auth-api/issues/157))** — offline [AI Operations Security Matrix](docs/features/AI_OPERATIONS_SECURITY_MATRIX.md) covering provider settings/roles, resolution/fail-closed, budgets/usage, `reencrypt-ai`, diagnostics and public-chat absence; [AI operations runbook](docs/user/deploy/33-ai-operations-runbook.md); SECURITY/docs/roadmap updates; refreshed OpenAPI/Postman/TypeScript artefacts; Go/TS SDK checks and full security/docs gates; draft [v2.2.0 release notes](docs/releases/v2.2.0.md).
- **Read-only AI operations diagnostics (v2.2, [#156](https://github.com/gjovanovicst/golang-auth-api/issues/156))** — assistant tools `get_sso_status` (domains/providers/policies without secrets/metadata tokens), `get_scim_status` (token metadata, provisioned counts and recorded failure summaries without hashes/tokens/bodies) and `get_ai_status` (effective provider source/model, budget/warning and current-month safe usage breakdowns). SCIM API errors now record a safe `SCIM_OPERATION_FAILED` audit summary; registry tests cover org scoping and secret redaction.
- **AI keyring rotation tool (v2.2, [#155](https://github.com/gjovanovicst/golang-auth-api/issues/155))** — `reencrypt-ai` / `make reencrypt-ai` migrates both deployment `ai_settings` and every `organization_ai_settings` BYO key to the current keyring version, with `-dry-run`, base64 decode/decrypt/re-encrypt/round-trip verification, idempotency, unknown-version and corrupt-ciphertext failures; runbook and AI rotation docs updated.
- **Organisation AI token budgets, usage accounting and reporting (v2.2, [#154](https://github.com/gjovanovicst/golang-auth-api/issues/154))** — daily/monthly UTC organisation token budgets, warning threshold and optional per-admin daily limits that only tighten the deployment cap, enforced before every provider call with safe stop messages; provider/model/usage source on assistant messages, provider-reported usage with conservative local estimates when omitted, and org usage API `GET /admin/organizations/{id}/ai-usage` plus AI Operations GUI breakdowns by UTC day, admin and provider/model (no message content). Includes budget/warning/per-admin/monthly/estimate tests, PostgreSQL usage-report test, assistant-panel budget/usage display and docs.
- **Per-organisation AI provider resolution (v2.2, [#153](https://github.com/gjovanovicst/golang-auth-api/issues/153))** — the assistant resolves the active organisation's settings on every turn/status: deployment `AI_ENABLED`/enabled is the global kill switch, org `enabled=false` disables the organisation, `mode=byo` uses only its provider and fails closed, and `mode=default` falls back to the deployment provider; deployment env provider/key overrides apply only to the deployment default, `AI_ALLOW_ORG_PROVIDER_CONFIG=false` locks BYO (saving and existing rows fail closed), org settings are used by the provider test, and the assistant status/JS exposes the effective provider source. Resolution tests cover default/BYO/disabled/global-kill/lock and env precedence.
- **Organisation AI settings foundation (v2.2, [#152](https://github.com/gjovanovicst/golang-auth-api/issues/152))** — additive migration `20261239` for repository-backed `organization_ai_settings` (enabled/mode/BYO provider fields/write-only encrypted key/tuning/token budgets/warning threshold) and provider/model/source metadata on assistant messages; owner-level `GET/PUT /admin/organizations/{id}/ai-settings`, `POST .../ai-settings/test`, a read-only-plus-edit **Security → AI Operations** GUI page, CSRF/audit/test-skip coverage and owner/super/org-admin role isolation. Provider selection and budget enforcement arrive in the following v2.2 slices.

## [2.1.0] - 2026-12-28

### Added
- **v2.1 federation security matrix, runbook and release notes ([#138](https://github.com/gjovanovicst/golang-auth-api/issues/138))** — offline OIDC/SAML security tests for valid login, JIT/linking, replay, tampered token/assertion, wrong issuer/audience/org/provider, expired state, provider outage and wrong browser nonce; the [federation security matrix](docs/features/FEDERATION_SECURITY_MATRIX.md), [operations runbook](docs/user/deploy/32-federation-operations-runbook.md) (IdP setup/rotation, domain transfer, key/cert rotation, outage, break-glass, incident/rollback) and [v2.1.0 release notes](docs/releases/v2.1.0.md); `reencrypt-sso` command for OIDC-secret keyring migration; Go/TS SDK checks, OpenAPI/Postman/TS artefacts and milestone docs updated.
- **Owner-managed organisation admin memberships (v2.1, [#137](https://github.com/gjovanovicst/golang-auth-api/issues/137))** — `/admin/organizations/{id}/admins` now accepts organization-bound admin keys for their own organization in addition to super-admin/global keys; cross-org targets return 404, super-admin creation/adding remains blocked, last-owner demote/remove guards remain, and membership add/remove are idempotent for the same role/absent rows. Scope enforcement (`organizations:read`/`write`), audit coverage, Swagger/admin/multi-tenancy docs and integration tests added.
- **SCIM 2.0 completion (v2.1, [#136](https://github.com/gjovanovicst/golang-auth-api/issues/136))** — SCIM `.search` for Users/Groups, `If-Match` optimistic locking (412 `invalidVers`), `id` filters, explicit `501` for Bulk/attribute selection, and safe per-application access revocation: group member removal revokes sessions/tokens only when no direct membership or other team role grant remains. Groups still map to admin-owned team role grants (no IdP-asserted RBAC); duplicate/soft-deleted users, cross-org isolation, token scope and deprovisioning covered by PostgreSQL integration tests. SCIM/admin/multi-tenancy docs and tests updated.
- **Enterprise SSO admin GUI, IdP setup and support docs (v2.1, part 2 of [#135](https://github.com/gjovanovicst/golang-auth-api/issues/135))** — owner/super-admin GUI page at Security → Enterprise SSO for DNS domains, OIDC/SAML provider create/edit/test/delete (write-only secret/kept metadata), and org/app `optional`/`required` policy with lockout guards. Includes Entra ID, Okta and Keycloak setup docs (Entra `verified_primary_email` OIDC claim support added), break-glass/support runbook, template tests and regenerated API artefacts.
- **Enterprise SSO policy enforcement (v2.1, part 1 of [#135](https://github.com/gjovanovicst/golang-auth-api/issues/135))** — org/app `optional`/`required` policy admin API, effective policy resolution, password-login enforcement for verified domains with an enabled provider that accepts the domain, lockout guards (cannot require before domain verification/provider, no blocking when no provider accepts the domain), public `sso_required` flags for app-config/providers, and break-glass admin GUI local login documented. Policy changes are audited. GUI and broader IdP setup/support docs remain.
- **Enterprise SAML SP login/ACS/JIT (v2.1, part 2 of [#134](https://github.com/gjovanovicst/golang-auth-api/issues/134))** — SAML AuthnRequest via HTTP-Redirect, per-provider ACS with crewjam/saml signature/issuer/destination/InResponseTo/conditions validation, Redis assertion replay protection, browser-bound single-use RelayState, shared OIDC/SAML identity linking/JIT and one-time `sso_code` exchange. Adds SAML login tests against a signed test IdP, SAML guide, CHANGELOG and generated API artefacts; SAML SLO, IdP-initiated login, SP-signed requests/encrypted assertions, policy and GUI remain.
- **Enterprise SAML provider metadata/config (v2.1, part 1 of [#134](https://github.com/gjovanovicst/golang-auth-api/issues/134))** — admin API `POST/…/sso-providers/saml` and `PUT/…/sso-providers/{id}/saml` import and validate IdP metadata (entityID, SSO/SLO endpoints and signing certificates, with size/DOCTYPE guards), derive the IdP configuration, and support JIT/allowed-domain/default-team settings. The public provider-specific SP metadata endpoint is `GET /auth/sso/saml/metadata/{provider_id}` (provider-specific entityID/ACS URL); SAML start/ACS login and JIT will follow in the next slice. Includes metadata/SP tests, Swagger/Postman/TS types and design/doc updates.
- **Enterprise SSO foundation and OIDC SP login (v2.1, part 1 of [#133](https://github.com/gjovanovicst/golang-auth-api/issues/133))** — additive migration `20261238` adds globally unique DNS-verified organisation domains, per-organisation OIDC/SAML provider configuration (OIDC client secrets AES-256-GCM-encrypted with the existing versioned keyring), provider-subject external identity links and org/app SSO policy tables. Admin API endpoints let org-scoped keys manage domain TXT challenges/verification and OIDC provider CRUD, with discovery/JWKS Test connection (no token exchange), discovery-issuer consistency, redirect blocking, loopback-only HTTP and verified-domain/default-team validation. The public OIDC SP flow now starts with signed state + server-side nonce/PKCE, verifies ID tokens via the IdP JWKS, enforces verified email/verified domain/allowed domain, links by immutable subject, optionally JIT-provisions an org identity + app membership/default team, and returns a one-time `sso_code` for `/auth/sso/exchange` (tokens never in the callback URL; browser-bound single-use code). Includes unit tests (including fake IdP/RSA-signed ID token and JIT/linking against PostgreSQL), migration/rollback test, Swagger, SDK types and an [SSO guide](docs/user/deploy/28-enterprise-sso.md). SAML SP, policy enforcement, GUI and SCIM completion follow in the remaining v2.1 PRs.

## [2.0.0] - 2026-12-27

### Security
- **Go 1.26.12 standard-library security baseline (pre-2.0.0 scan)** — `go.mod`, the Go SDK module, CI (`go-version`), the release build (`go-version-file`), and both Docker builder images are now on Go 1.26.12. A pre-release `govulncheck ./...` on the Go 1.26.0 module reported 45 reachable standard-library vulnerabilities (net/http, net/url, crypto/tls/x509, html/template, mime/multipart, encoding/xml/asn1, net/mail and net/textproto); all are fixed in 1.26.12. Also bumps `filippo.io/edwards25519` 1.1.0→1.1.1 to clear the one non-reachable imported-package advisory. CI now runs `govulncheck` in the security job; `gosec` (with `.gosec.json`, excluding ignored local `tmp/`) reports 0 issues; `npm audit` for the TypeScript SDK reports 0. Docs/prerequisites updated to Go 1.26.12+.
- **Go 1.26 toolchain and dependency security update** — raises the minimum Go version to 1.26 and upgrades `golang.org/x/net` to v0.64.0, `golang.org/x/text` to v0.44.0, `github.com/jackc/pgx/v5` to v5.9.2, plus matching `x/crypto`/`x/sys`/`x/term`/`x/tools`/`x/sync`/`puddle` releases. Clears all 8 reachable `govulncheck` findings from the v1.3.1 dependency scan (HTTP/2 server DoS/panic family, x/text panic/infinite loop, pgx SQL injection via dollar-quoted literals); `govulncheck ./...` reports 0. Docker builder, CI and README use Go 1.26. No API/schema changes. Also released as v1.3.2.

- **OIDC consent user binding** — `POST /oidc/{app_id}/authorize` no longer trusts the posted `user_id`. The signed consent token carries the authenticated user only after a successful login or an existing OIDC session, is bound to the app id, and consent approval takes the user from that token; anonymous login-page tokens cannot issue codes. Malformed/mismatched user ids are rejected. Fixes a reported account-impersonation bypass for non-2FA users on OIDC-enabled applications. Regression test covers user binding, app binding, anonymous tokens and tampering.
- **API key scopes actually enforced** — DB-backed admin and app keys now have `AdminScopeMiddleware` / `AppScopeMiddleware` on every `/admin/*` and `/app/:id/*` route, and `AdminMetricsScopeMiddleware` on the admin-key protected `/metrics` endpoint: empty scopes deny, resource `resource:read`/`resource:write` and `resource:*`, broad `admin:*`/`app:*`, and `*` are supported. Static `ADMIN_API_KEY` stays unrestricted. API Key GUI text now says empty scopes deny (not “unrestricted”); API key docs list the resource names. A route-inventory test reads `cmd/api/main.go` and fails if an admin/app route lacks a scope mapping, and a wiring test ensures every admin-key group has a scope middleware. **Behaviour change:** existing DB-backed keys with empty scopes are now denied; assign explicit scopes (or `*`) to keep using them.
- **Admin GUI 2FA brute-force protection** — `/gui/2fa-verify` now allows 5 attempts per temporary login token and invalidates the token when the limit is exceeded; a per-account failure counter also revokes the temporary token after 5 failed codes. `/gui/2fa-resend-email` allows 3 requests per 10 minutes per token. Both use the existing rate limiter (Redis + in-memory fallback) and return a clear error. Tests cover per-token budgets and independent tokens.
- **Client IP hardening** — `gin.Default()` now calls `SetTrustedProxies` from the new `TRUSTED_PROXIES` env setting, which defaults to empty (trust no proxy). `util.GetClientIP` uses `c.ClientIP()` instead of reading `X-Forwarded-For`/`X-Real-IP`/`CF-Connecting-IP` directly, so arbitrary clients can no longer spoof the IP used by rate limits, IP rules and audit entries. `TRUSTED_PROXIES` is documented in `.env.example` and the configuration reference; tests cover untrusted/trusted/remote-peer cases. `SECURITY.md` updated for scopes, 2FA limits, trusted proxies and OIDC consent binding.

### Fixed
- **Assistant public OIDC client flags** — `create_oidc_client` now explicitly updates `is_confidential=false`, `pkce_required=true` and the requested `require_consent` value after insert; GORM's model defaults were overriding the zero-valued `is_confidential` field and storing public PKCE clients as confidential. Existing clients can still be corrected with `update_oidc_client` (this was the reported Transora/Adaleks issue).
- **Assistant reply language** — the system prompt now explicitly follows the language/script of the latest user message for **every language the provider supports** (Serbian Latin and Cyrillic included, Russian in Russian, English in English, any other language in that language); earlier conversation history, documentation snippets and tool results cannot override that rule. A prompt regression test covers the general and Serbian/script instructions.

### Added
- **Sidebar organization switcher** — the active-organization selector now lives in the left sidebar on every authenticated admin page instead of being duplicated on 19 page bodies. It remembers the choice in `gui_active_org`, reloads the current page with the new scope, shows the caller's role (Super-admin/Owner/Admin), and gives super-admins a Manage link to Organizations; tenant/application stay page-local filters.
- **Assistant slash commands** — local composer commands `/help`, `/new`, `/clear` (confirm-gated delete), `/history`, `/attach`, `/usage`, `/status`, with a filtered `/` command menu (click/Tab completion) and local help/status notes. Commands never call the provider, consume tokens or enter conversation history/audit; unknown commands show an error.
- **Assistant image attachments** — the admin composer accepts up to three PNG/JPEG/WebP screenshots per message (5 MB each, 10 MB total) with previews/removal and a secrets warning; server validates multipart uploads by sniffed MIME/limits, forwards images to OpenAI-compatible/Anthropic vision requests only for the current turn, and does not persist image bytes in conversation history. Provider adapters emit proper image content blocks; model must support vision. Docs, SECURITY and tests cover MIME/limits/transport.
- **Assistant Markdown tables** — GFM-style pipe tables (header/separator/body, left/center/right alignment, inline code/bold/links) now render as escaped bordered tables with horizontal scrolling; raw HTML inside cells stays escaped. Tests cover tables, alignment, escaping and normal rendering.
- **Resizable assistant panel** — default width is now 720px (viewport-bounded) instead of 440px; the panel has a drag/touch/keyboard left-edge resize handle, a **Maximize/Restore** full-screen toggle, a **Minimize** control and remembers the chosen width in browser localStorage. The Close (X) button is separated from the action cluster and pinned to the far right of the header.
- **Assistant application setup tools (follow-up to #93/#96)** — `create_application` (tenant, name/description/frontend URL, 2FA/passkey/magic-link/SMS/trusted-device flags, optional OIDC enable; seeds default RBAC roles), broader `update_application` allowlist for safe app configuration (login/2FA flags, password policy, token TTLs, rate limits, audit retention, branding, OIDC enabled/TTL/issuer, brute-force/captcha site key), CORS settings in the safe `update_setting` allowlist, and `create_oidc_client` for public PKCE clients (no client secret accepted/returned; confidential clients and all credential operations remain human-only). The assistant can now create the Transora app in the Adaleks tenant and propose CORS/OIDC setup step by step with human confirmation.
- **Assistant documentation, runbook and release notes entry (v2.0, [#96](https://github.com/gjovanovicst/golang-auth-api/issues/96))** — operator guide now includes enabling/provider setup, the shipped read/write tool catalog and examples, confirmation/audit semantics, what the assistant refuses, privacy/data-flow, retention/clear, threat model and new-tool checklist. Admin GUI docs describe the AI Provider page, assistant panel, action cards and usage summary; the runbook gained AI-unavailable triage, provider-key rotation, an `via=ai-assistant` audit query and an incident checklist; README/docs index link the guide; `.env.example`/configuration reference remain complete for `AI_*`; a draft v2.0.0 release-notes entry was added.
- **Assistant test harness and offline golden cases (v2.0, [#95](https://github.com/gjovanovicst/golang-auth-api/issues/95))** — new `internal/ai/aitest` scripted HTTP provider speaking OpenAI-compatible and Anthropic streaming formats (text/tool calls/usage, delays, raw/malformed streams, 401/429/5xx, request capture), offline provider adapter tests, golden assistant cases through real adapters + real read-tool registry (docs search/tool data, fail-closed provider error), and an env-gated `AI_LIVE_TEST=1` live smoke that is skipped by default. CI runs everything offline with no API key; docs explain the harness and live smoke.
- **Assistant safety, privacy and cost controls (v2.0, [#94](https://github.com/gjovanovicst/golang-auth-api/issues/94))** — per-admin **and per-GUI-session** message rate limiting, optional per-admin/organisation UTC-day token cap (`AI_DAILY_TOKEN_LIMIT`), visible 30-day/today usage summary in the assistant panel (from stored message usage, no content), malicious-tool-output injection regression proving prompt-injected writes still require confirmation, and documented threat model + new-tool security checklist in the assistant guide and `SECURITY.md`. Existing controls retained and documented: prompt-injection `<tool_data>` boundary, allowlist/redaction, tool caps, write confirmation/audit, kill switch, provider timeout/error handling, retention/delete, egress notice and provider URL validation.
- **Confirmed assistant write actions (v2.0, [#93](https://github.com/gjovanovicst/golang-auth-api/issues/93))** — allowlisted write tools propose actions instead of mutating: pending `assistant_actions` rows (migration `20261237` + rollback) bind the admin, active organisation, GUI session, conversation and canonical args hash with a 10-minute TTL; the chat panel renders a Confirm/Cancel action card, with typed `DELETE` for destructive tools. Only a CSRF-protected confirmation route for the same admin/session/organisation can claim and execute an action; double-confirm returns the stored result without repeating execution; cancelled/expired/failed actions change nothing. The first catalog covers applications (name/description), IP rules, user unlock, RBAC roles, tenants, email types, email suppressions, safe DB-backed settings, OIDC client metadata, webhook endpoint active flag and global audit retention. Password/2FA/API-key/SMTP/DSN/ingestion/OIDC-client-secret/webhook-secret/AI-provider/admin-credential operations are excluded; strict schemas/decoding reject hidden or secret fields. On success the confirmation service writes exactly one `ADMIN_ACTION` entry (`ai:<tool>`, target/app/org/via/tool/args hash/summary/confirmed), and the generic confirming-route audit entry is suppressed. Tests cover no-change-before-confirm, one execution, idempotent double-confirm, cancel/expiry/session binding, destructive typed confirmation, validation failure with no audit, secret-field rejection and docs/CHANGELOG.
- **Read-only admin assistant tools (v2.0, [#92](https://github.com/gjovanovicst/golang-auth-api/issues/92))** — a bounded read-only tool registry is wired into the assistant: `search_docs` over embedded user-guide Markdown + the generated OpenAPI spec, `get_api_operation` by method/path, and organisation-scoped read tools for tenants, applications, users, IP rules, RBAC roles/permissions, API-key metadata, OIDC client metadata, email servers/suppressions, webhook endpoints/deliveries, activity logs, effective non-sensitive settings and per-application session counts. Raw model rows are mapped through explicit allowlist DTOs so password hashes, TOTP/recovery secrets, API-key hashes, OIDC client secret hashes, SMTP/DSN/ingest secrets, webhook signing secrets, payload/response bodies and activity-log details never reach the provider. Tool results are wrapped in `<tool_data>` delimiters, the system prompt states they are untrusted data, calls have a 10 s/32 KB cap and bounded row limits; docs search and all tool schemas are registered. `main` wires the registry after the settings service; docs (`27-admin-assistant.md`), changelog and tests cover definitions, docs search, API operation lookup, argument validation, caps and secret-redaction for every read-tool DTO. Confirmed write actions follow in #93.
- **Admin assistant chat panel with streaming (v2.0, [#91](https://github.com/gjovanovicst/golang-auth-api/issues/91))** — global bottom-right **AI** launcher on every authenticated admin page opening an offcanvas panel with streamed replies, Raw-safe Markdown rendering (escape-first server renderer; `<script>`, event-handler markup, `javascript:`/`data:` links covered by tests), tool-call cards, Stop, New chat, Delete, unavailable state, sessionStorage history restore and keyboard support. A **History** button lists the signed-in admin's latest 20 conversations in the active organisation and loads/continues any saved conversation; the list refreshes after each turn and after delete. Admin- and organisation-scoped conversations (`assistant_conversations`/`assistant_messages`, migration `20261236` + rollback) with per-message input/output usage, tool-call/result JSONB, title from the first message and cascade delete. Endpoints under `guiAuth` (CSRF + GUI auth): status, list/create/get/delete conversations, SSE `POST .../messages` (`delta`/`tool_call`/`tool_result`/`usage`/`done`/`error`), and cancel; another admin or another active organisation gets 404. Server-side provider loop with tool registry seam (empty until #92), multi-step limit (`AI_MAX_STEPS`, default 8), context cancellation on Stop/disconnect, provider timeouts, empty-response and provider-error handling, history trimming (24 messages/24k chars), 16k-char message cap, 64KB request cap and per-admin rate limit (`AI_RATE_LIMIT_PER_MINUTE`, default 30, in-process). Page context contains only `/gui` path, active page name and a UUID app id validated to belong to the active organisation; organization/admin ids are added server-side; no forms, request bodies or secrets are collected. Retention worker deletes idle conversations after `AI_CONVERSATION_RETENTION_DAYS` (default 30) at startup and every 6 hours. Chat routes are excluded from `ADMIN_ACTION` audit; provider settings and future tool executions remain audited. Docs: chat panel, history, page context, transport, retention/rate limits, Markdown safety and current read-only scope in `27-admin-assistant.md`; config reference, `.env.example`, migration guide, admin GUI table and CHANGELOG updated. Unit tests: Markdown XSS/formatting, provider loop text/usage, tool call loop/max steps, provider error, Stop cancellation, rate limit, history trimming, conversation isolation and retention cleanup, plus manual GUI/curl checks for streaming, safe final HTML, Stop, delete, auth/CSRF and cross-admin 404. Tool registry wiring, read tools and confirmed write actions follow in #92–#93.
- **AI provider settings and adapters (v2.0, [#90](https://github.com/gjovanovicst/golang-auth-api/issues/90))** — deployment-wide `ai_settings` (migration `20261235`, one default row) editable on the super-admin **AI Provider** page (`/gui/ai`, linked from Settings): enabled toggle, provider (`openai-compatible` or `anthropic`), base URL, model, write-only API key, Azure/Anthropic API version, max output tokens, temperature, timeout, and **Test connection** (latency/model/safe error). Stored keys are AES-256-GCM encrypted with the webhook rotation keyring; empty input keeps the stored key and a checkbox removes it; keys are never returned/rendered/logged. Environment variables (`AI_ENABLED`, `AI_PROVIDER`, `AI_BASE_URL`, `AI_MODEL`, `AI_API_KEY`, plus API version/token/temperature/timeout) override DB values and are shown as source badges; `AI_API_KEY` is runtime-only. Provider adapters use stdlib HTTP+SSE with streaming chat/tool calls, OpenAI-compatible (OpenAI/Azure/OpenRouter/Ollama/LM Studio) and Anthropic Messages, with timeout/context cancellation, sanitized errors, public-https/local-http base URL validation, no cross-host redirects, and local-keyless Ollama support. Saves are `ADMIN_ACTION` audited; Test connection is excluded from mutation audit. Docs cover provider setup, key rotation/keyring, precedence, egress notice and disabled behavior; `.env.example`, configuration reference, runbook, migration guide, admin GUI docs and CHANGELOG updated. Unit tests cover both adapter families (text stream, tool calls, 401/429/5xx, timeout), test connection, URL validation, env precedence, encrypted key storage/preservation/clear and no-key local usability. Assistant chat/tools/confirmations follow in #91–#96.
- **SCIM 2.0 provisioning** — new `/scim/v2` server scoped to one organisation per SCIM bearer token: Users (organisation identities; `userName`/emails/name/active/externalId), Groups (teams; displayName/externalId/members), ServiceProviderConfig/ResourceTypes/Schemas, list filters + startIndex/count/sort, RFC-shaped PATCH (add/replace/remove for documented paths), ETag/meta.version, standard error envelopes, duplicate 409s and cross-org 404 isolation. `active=false` deactivates and revokes sessions/tokens/trusted devices across the identity's apps while retaining memberships; DELETE soft-deprovisions (deactivate, revoke, remove direct app memberships and team memberships, keep the user row). SCIM Group membership drives team membership/inherited access; role grants stay admin-managed. Tokens are created/rotated/revoked in the new **SCIM Provisioning** GUI page (owner/super-admin) and super-admin admin API (`/admin/scim-tokens`, hashed at rest, plaintext only at creation/rotation). Migration `20261234` adds `scim_tokens` and SCIM external-id mapping columns. SCIM provisioning writes `ADMIN_ACTION` audit entries with `source=scim`/token label. New guide `docs/user/deploy/26-scim.md` covers Okta, Entra ID, Keycloak, token rotation, supported attributes/filters/PATCH and limitations; admin/multi-tenancy/migration docs, Swagger, Postman and TS updated. E2E covers token hashing/scope/rotation/revocation, user/group provisioning, PATCH, deactivation session revocation, cross-org isolation.
- **#88 acceptance fixture and v2 upgrade guide** — automated PostgreSQL migration test (`internal/database/tenancy_migration_test.go`) builds a v1.3 fixture with duplicate users, runs `20261227`–`20261231`, asserts organisation/default-org mapping, preserved tenant/app IDs, super-admin/key scoping, canonical merge, forced password reset, 2FA copy, alias/reference remapping and unique org email, and separately verifies the additive rollback scripts. The v2.0 upgrade guide now covers the maintenance window, migration order, verification and restore-from-backup rollback; the draft v2.0.0 release notes include the tenancy section.
- **Final #88 tenancy pass** — `activity_logs.organization_id` (migration `20261232`, backfilled from app→tenant→organisation, indexed, FK with `ON DELETE SET NULL`; new log rows stamped with the application organisation and org-scoped log queries use the column; API response includes `organization_id`). Webhook deliveries now carry a top-level `org_id` next to `app_id` (`omitempty`; resolved from the app, additive), and the event registry adds `user.membership_added`, `user.membership_removed` and `user.deleted` (dispatched for direct admin/confirmation membership changes and identity deletion). The `app_access_confirmation` email type and its global default template are seeded (migration `20261233`) so the new single-use access confirmation email is admin-editable; built-in fallback template remains. Docs/migrations/CHANGELOG/Swagger/Postman/TS updated; migration/rollback and seed rollback tested.
- **Organisation-level user identity switch (v2.0, part 10c of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — **breaking**: migration `20261231` merges duplicate users per organisation/normalised email (canonical earliest, profile/verified merge, forced password reset on differing hashes, 2FA copy rules, remap of social/passkey/trusted-device/OIDC/roles/teams/memberships, aliases), enforces unique `(organisation, lower(email))` and drops `users.app_id`. Login/refresh/registration now use the organisation identity; effective app access is direct membership OR team role grant (additive, enforced on access tokens, session creation, refresh and middleware with org/app agreement). Tokens gain `org_id` and pre-switch tokens are rejected (re-login). Registration for an existing org email is generic and, when the identity lacks the app, sends a single-use app-access confirmation link that adds the membership and verifies the email; an existing member's unverified email resends verification. Admin user listing/export/filtering for an app is the direct+team union; import adds a membership for an existing org identity; user detail includes organisation and memberships; team pickers/list show accessible apps. Password change/reset and 2FA changes revoke sessions/tokens across all of the identity's apps; account deletion removes the org identity and all memberships; admin removal revokes only the app access. Profile export carries `organization_id`, memberships/team access and sessions/trusted devices across accessible apps. Migration rollback requires restore-from-backup (documented); E2E covers duplicate registration/confirmation/login/org_id/membership removal; migration tested with a synthetic duplicate (merge, alias, team remap, forced reset, app_id drop).
- **Application access management (v2.0, part 10b of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — user detail now has an **Application Access** panel and admin API `GET/POST /admin/users/{id}/memberships`, `DELETE /admin/users/{id}/memberships/{app_id}` for direct app memberships (org-scoped, audited, foreign orgs 404). Access inherited through team role grants is listed read-only; effective access is computed as direct membership OR team-derived access, and removing a direct membership revokes RBAC cache/sessions only when no access remains. This is the membership/access layer for the next org-identity auth switch; runtime login/token behaviour is still application-scoped. Docs/CHANGELOG/Swagger/Postman/TS updated.
- **Org-level user identity foundation (v2.0, part 10a of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — adds `users.organization_id` (backfilled app→tenant→organisation, NOT NULL), `user_app_memberships` (one direct membership per existing user backfilled) and `user_aliases`, plus a non-unique `(organization_id, lower(email))` index (becoming unique after the upcoming duplicates merge). Registration, social login and admin user import now store the user's organisation and a membership. Migration `20261230` (+rollback) is transactional. **Auth behaviour is intentionally unchanged in this step** — login/tokens/sessions remain application-scoped and `users.app_id` stays; the breaking merge of duplicate org users, auth/membership enforcement, token `org_id` and team-member remapping follow in the next PR. Docs/CHANGELOG updated.
- **Teams and inherited team roles (v2.0, part 9 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — new organisation-level `teams`, `team_members` and `team_roles` tables (migration `20261229` + rollback), with a **Teams** GUI page and `/admin/teams*` admin API scoped to the active organization. Teams can add existing users of the organization's applications, grant application roles, and every member inherits those roles/permissions in the RBAC resolver (direct roles and team roles are unioned and deduplicated). Membership/role/deletion changes invalidate RBAC caches and revoke affected users' sessions for the affected applications; role permission changes/deletion invalidate team-inherited users too. SCIM-ready model; uses current application-scoped user rows until the org-level identity migration (same email across apps is a separate row; migration preserves/remaps ids). Admin API and GUI covered; docs/migrations/CHANGELOG/Swagger/Postman/TS updated.
- **Organization admins and org-bound admin keys (v2.0, part 8 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — org admin accounts are now usable: `admin_org_memberships` (`owner`/`admin`) drive GUI access, super-admins see every organization, org admins only their memberships, and system-wide pages (Organizations, Permissions, Email Types, Settings, Monitoring) are super-admin only. New **Org Admins** page lets super-admins and owners create org admins, add existing admins, change roles and remove memberships; the last owner cannot be demoted or removed. Admin API `/admin/organizations/{id}/admins` (super-admin key) lists/creates/updates/removes memberships. `api_keys.organization_id` binds admin API keys to one organization: an org-bound key implicitly targets its org, rejects a conflicting `X-Organization-ID` with 400, cannot use super-admin-only operations (organization CRUD, membership API, permission/email-type writes, metrics), and is deleted with its organization. The static/env key and existing/new global DB admin keys remain super-admin keys. GUI API Keys shows global admin keys only to super-admins; org admins can create org-bound admin keys. New migration `20261228_add_admin_key_org_scope.sql` (+rollback).
- **Admin webhook, OAuth and OIDC scoping (v2.0, part 7 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — Webhooks, OAuth provider configs and OIDC clients are scoped to the active organization: webhook endpoint lists/filters/CRUD, delivery logs/redelivery and admin API `/admin/webhooks*` + `/admin/apps/{app_id}/webhook*` validate the app/endpoint/delivery; OAuth config CRUD/list/toggle and `POST /admin/apps/{id}/oauth-config` validate the app; OIDC client lists/CRUD/secret rotation/metadata export-import/signing-key rotation (GUI and `/admin/oidc/apps/{id}/...` admin API) validate app and client ownership. Swagger documents `X-Organization-ID` on these endpoints. Deployment-global resources (permissions registry, email types, email variables, settings) stay global; org-scoped admin accounts/keys, breaking org-level user migration, teams and SCIM remain for the following #88 work.
- **Admin email, IP-rule and log scoping (v2.0, part 6 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — Email servers/templates/suppressions, IP rules and activity logs are scoped to the active organization: app selectors use its applications, per-app resources of another organization answer 404, and lists only include its rows (global email configs/templates remain super-admin defaults; email types and the audit-retention preset stay global). Admin API email server/template/suppression endpoints, the app-scoped send-email/email-config/email-test endpoints, IP-rule endpoints and `/admin/activity-logs` honour `X-Organization-ID`; Swagger documents the header. Webhooks, OAuth provider configs and OIDC clients follow in the next #88 PR.
- **Admin RBAC and session-group scoping (v2.0, part 5 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — Roles, User Roles and Session Groups are scoped to the active organization: roles/user-roles app selectors and user search use the active organization's applications (foreign roles, role assignments, users and apps answer 404), and session-group tenants/apps, group CRUD and app membership actions are limited to the active organization. Admin API `/admin/rbac/roles*` and `/admin/rbac/user-roles*` honour `X-Organization-ID` (foreign app/role/user → 404; the permissions registry remains deployment-global). Docs/CHANGELOG/swagger updated.
- **Admin API-key, session and dashboard scoping (v2.0, part 4 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — the Dashboard stats/recent activity, the API Keys page (app-key list filtered by the active organization; app selectors for creating/editing keys; foreign app keys answer 404) and the Sessions page (app filter/list/detail/revoke actions limited to the active organization's apps; foreign sessions/users answer 404) are scoped to the active organization. Global admin API keys remain visible/manageable only as super-admin keys. Users, Tenants and Applications keep their existing scope; roles/user roles and the remaining modules follow in the next #88 PRs.
- **Admin user scoping (v2.0, part 3 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — the Users page gained the organization selector and its list/app filter, detail view, activate/deactivate, unlock, import, export, trusted-device, social-link, passkey and user-session actions are scoped to the active organization; users from another organization answer 404, import targets must belong to the active organization, and the scoped app list drives the filter and import. The admin API honours `X-Organization-ID` on `GET /admin/users/export`, `POST /admin/users/import` and the trusted-device endpoints (unknown app/user returns 400/404). Other admin resources remained global at this step (API keys, sessions and dashboard are scoped in part 4; roles and the rest follow later), and all admin accounts remain super-admins until the following #88 PRs.
- **Admin organization context (v2.0, part 2 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — the admin GUI resolves an active organization (`gui_active_org` cookie, falling back to the default organization) and shows an organization selector on the **Tenants** and **Applications** pages; those pages, their forms and mutations are scoped to it, and tenants/applications of another organization answer 404. The admin API honours the optional `X-Organization-ID` header on `GET/POST /admin/tenants`, `POST /admin/apps` and `GET /admin/apps/{id}` (tenant creation inherits the active organization, a conflicting body `organization_id` is rejected, cross-organization access is refused); an unknown header is a 400. `ADMIN_ACTION` entries include `organization_id` when the request has an active organization. Admin accounts remain super-admins: manually demoted accounts can only reach logout/My Account until the remaining admin surfaces, org-admin management and teams are scoped in the following #88 PRs.
- **Organisation foundation (v2.0, part 1 of [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88))** — migration `20261227` adds the organisation layer above tenants: one organisation per existing tenant (the default tenant gets the well-known default organisation id), `tenants.organization_id`, `admin_accounts.is_super_admin` (existing admins become super-admins) and the `admin_org_memberships` table. New `/admin/organizations` CRUD API and an **Organizations** GUI page manage the top-level boundary; an organisation can only be deleted once it owns no tenants. Tenant creation accepts an optional organisation (API `organization_id`; the GUI uses the active organization) and defaults to the default organisation; tenant lists and API responses show the owning organisation. A tenant cannot be moved between organisations. Org-scoped admin access, teams, org-level users and SCIM follow later in v2.0; user/application scoping is unchanged by this step.

## [1.3.0] - 2026-12-24

### Added
- **SMTP DSN/ARF mailbox reader** — an opt-in per-application reader polls an IMAP mailbox (TLS) or a local Maildir for Delivery Status Notifications (RFC 3464) and abuse reports (RFC 5965): 5.x.x / permanent failures and ARF `abuse` reports suppress, 4.x.x / delayed reports count towards the soft-bounce policy, delivered/relayed/fraud/non-report mail is ignored. It reuses the provider-webhook classification, dedupe and `EMAIL_SUPPRESSED` audit; messages are marked seen (IMAP `\Seen`, Maildir `cur/` + `S`) only after the events are stored, never deleted, and malformed/failed messages are logged and retried. IMAP settings (host, port, username, password encrypted with the webhook keyring, or a Maildir path) live in the application form; the poll interval and mailbox are `EMAIL_DSN_POLL_INTERVAL_MINUTES` / `EMAIL_DSN_MAILBOX` ([#72](https://github.com/gjovanovicst/golang-auth-api/issues/72)).
- **Self-service user data export** — `GET /profile/export` (permission `user:read`) returns the caller's own data as a JSON attachment: profile fields, 2FA status (no secrets or recovery codes), linked social accounts, passkey metadata (no credential ids or public keys), role assignments per application and active-session metadata (no session ids or tokens). Only the caller's rows are read; each export writes a `DATA_EXPORT` activity-log entry, classified as important ([#77](https://github.com/gjovanovicst/golang-auth-api/issues/77)).
- **Admin action audit trail** — every successful mutating request on the admin GUI or the admin API writes an `ADMIN_ACTION` activity-log entry (classified as important so the anomaly gate cannot drop it) with the admin (or `admin-api`), action (`METHOD <route template>`), target path, application id, `via` and status. Reads, failed requests, previews/test sends and IP checks are excluded, and request bodies are never stored. Implemented as a middleware on the authenticated admin groups so new mutations are covered automatically ([#76](https://github.com/gjovanovicst/golang-auth-api/issues/76)).
- **Breached-password screening** — an optional per-application check (off by default) rejects a password found in the Pwned Passwords corpus on registration, password reset and password change. Only the first five hex characters of the password's SHA-1 are sent to `api.pwnedpasswords.com` (k-anonymity); responses are cached in-process for 15 minutes and the check fails open with a log line when the API is unreachable. The application form has the toggle and a minimum breach count (default 1); the NIST 800-63B preset rationale now points at it ([#74](https://github.com/gjovanovicst/golang-auth-api/issues/74)).
- **Configurable database connection pool limits** — `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME_MINUTES` and `DB_CONN_MAX_IDLE_TIME_MINUTES` are read at startup; empty or 0 keeps Go's defaults (unlimited open, two idle), an invalid value stops startup with a message naming the variable, and the effective limits are logged as `[database] connection pool: ...`. Recommended starting points and PgBouncer guidance are in `.env.example`, the configuration reference and the runbook ([#75](https://github.com/gjovanovicst/golang-auth-api/issues/75)).

### Changed
- **Application form layout** — the application edit form is grouped into six tabs (General, Authentication, Security, Email, Branding, Advanced): rate limits moved to Security, password policy to Authentication, provider bounce webhooks and the DSN/ARF mailbox to the new Email tab, audit retention and the OIDC provider to Advanced, and Login Page Branding is its own Branding tab. Rate limits, audit retention, provider ingestion and the DSN reader collapse behind a Configure button with a configured/not-configured badge (open automatically when configured). Field names, validation and save behaviour are unchanged; the active tab is remembered per application.
- **`email_bounce_events` in AutoMigrate** — the v1.2 ingestion table was missing from the startup AutoMigrate list; fresh AutoMigrate-only databases now get it without running the SQL migration (the migration remains the production path).

## [1.2.0] - 2026-12-23

### Added
- **Email bounce/complaint ingestion** — a public endpoint per provider (`POST /webhooks/email/{ses|sendgrid|postmark}/{app_id}`) verifies SNS signatures (with `TopicArn` filtering and automatic subscription confirmation), SendGrid's ECDSA event-webhook signature, or Postmark basic auth; adapters share one interface and classification. Hard bounces and complaints suppress permanently, soft bounces after a per-application threshold (default 3) within a window (default 24 h) with an expiry (default 30 days), dropped/blocked events are recorded for manual review. Events are deduplicated per provider event id, application settings are edited in the application form (credentials, threshold/window/expiry), and every automatic suppression writes an `EMAIL_SUPPRESSED` activity-log entry naming the provider and event. The SMTP DSN/IMAP mailbox reader is not part of this change ([#49](https://github.com/gjovanovicst/golang-auth-api/issues/49)).
- **ID-token verification in both SDKs** — Go: `VerifyIDToken(ctx, config, rawToken, VerifyOptions{ClientID, Nonce, Leeway})` returning typed `IDTokenClaims` and sentinel errors (`ErrIDTokenSignature`, `ErrIDTokenIssuer`, `ErrIDTokenAudience`, `ErrIDTokenNonce`, `ErrIDTokenExpired`, `ErrIDTokenNotYetValid`, `ErrIDTokenMalformed`, `ErrIDTokenKeyNotFound`); TypeScript: `verifyIdToken(config, rawToken, { clientId, nonce, leewaySeconds })` using Web Crypto and `IdTokenError.code`. Both check RS256 only, verify against the cached JWKS and refetch it once when the token's `kid` is unknown ([#60](https://github.com/gjovanovicst/golang-auth-api/issues/60)).
- **Password policy presets** — the application form's Password Policy block has a preset selector (Custom, NIST 800-63B, PCI-DSS) that fills the eight `pw_*` fields from code constants in `internal/passwordpolicy`; Custom never overwrites existing values. The form shows the preset's rationale and warns when a field no longer matches the selected standard, and a save whose values differ from the posted preset returns the same explanation. Docs table in `25-admin-gui.md` is asserted against the constants by a test ([#59](https://github.com/gjovanovicst/golang-auth-api/issues/59)).
- **OIDC client metadata import/export and signing-key rotation** — a bundle (`format: auth-api.oidc-clients`, version 1) carries client metadata without any secret; import validates the whole bundle, reports conflicts instead of overwriting, issues fresh secrets once and supports a dry run. Both are on the OIDC Clients page and the admin API (`/admin/oidc/apps/{id}/clients/export|import`). Rotating the provider signing key (`POST /admin/oidc/apps/{id}/signing-key/rotate`, or the GUI) generates a new key, publishes the previous public key under its old `kid` until one ID-token lifetime has passed, and then omits it from the JWKS; the runbook gained the procedure ([#58](https://github.com/gjovanovicst/golang-auth-api/issues/58)).
- **Audit retention presets and per-application retention** — the Logs page has a retention card (severity defaults, 90/180/365 days, custom 1–3650) stored as the `AUDIT_RETENTION_DAYS` system setting, and each application can override it in its edit form. New rows use the precedence app override → global preset → per-severity defaults; saving a preset or override recomputes `expires_at` for the affected rows only (applications with an override keep theirs), and each change is logged as `RETENTION_UPDATED` with scope, old/new days and the admin ([#57](https://github.com/gjovanovicst/golang-auth-api/issues/57)).
- **Per-application rate limits** — the application form gained a Rate Limits block with `rl_login_per_min`, `rl_register_per_min`, `rl_2fa_per_min` and `rl_api_per_min` (NULL keeps the compiled-in default). The login, register, 2FA and remaining `api:*` limiters resolve the override per request through a resolver cached in Redis and invalidated when the application is saved; GUI and OIDC limiters keep their defaults ([#54](https://github.com/gjovanovicst/golang-auth-api/issues/54)).
- **Delivery and abuse metrics** — `webhook_pending_retries`, `webhook_dead_letters_total{reason}`, `webhook_delivery_attempts_total{outcome}`, `webhook_delivery_latency_seconds`, `email_suppressed_sends_total{reason}`, `email_send_failures_total{stage}` and `rate_limit_rejections_total{limiter}` are exported on `/metrics`. Labels are fixed small sets (no per-app or per-address labels); the runbook lists what to alert on for each ([#56](https://github.com/gjovanovicst/golang-auth-api/issues/56)).
- **Webhook encryption-key rotation** — the cipher now keeps a versioned keyring: `WEBHOOK_SECRET_ENCRYPTION_KEY` (with `..._VERSION`) encrypts, an optional `..._PREVIOUS` key decrypts rows written before the rotation, and `make reencrypt-webhooks` rewrites every stored secret with a round-trip check before writing. Startup fails when a stored version has no configured key, and no endpoint secret has to be handed out again ([#55](https://github.com/gjovanovicst/golang-auth-api/issues/55)).

## [1.1.0] - 2026-12-10

### Added
- **Go SDK** — a dependency-free client in its own module (`sdk/go/authapi`): typed methods with `context.Context`, a token store with automatic refresh-on-401, TOTP enrolment, password reset and the OIDC relying-party helpers (discovery, PKCE authorize URL, code exchange, userinfo, cached JWKS), plus retries for idempotent requests and a structured `APIError` ([#23](https://github.com/gjovanovicst/golang-auth-api/issues/23)).
- **Email suppression list** — addresses that hard-bounced, complained or were blocked are stored per application in `email_suppressions`; every send checks the list before the SMTP call and skips suppressed addresses with a log line. Manage it in the GUI (*Email Servers → Suppressed addresses*) or through `GET/POST/DELETE /admin/email-suppressions`; `soft_bounce` entries may carry an expiry, hard bounces and complaints are permanent ([#29](https://github.com/gjovanovicst/golang-auth-api/issues/29)).
- **Sender domain verification** — the SMTP config page can now check the From domain's SPF, DKIM (common selectors) and DMARC records, with `pass`/`warn`/`fail` per record and the looked-up values shown. Reports are stored on the config (`sender_check_status`, `sender_check_report`, `sender_checked_at`), reused for an hour and refreshable from the GUI or `POST /admin/email-servers/{id}/verify-sender?refresh=1` ([#30](https://github.com/gjovanovicst/golang-auth-api/issues/30)).
- **Webhook delivery log: filters, dead-letter view and manual redelivery** — deliveries can be filtered by status (`success`, `failed`, `pending`, `dead_letter`), event type, response-body text and a date/time range, in the Admin GUI and the admin/app API. A failed delivery can be replayed individually (`POST /admin/webhooks/deliveries/{id}/redeliver`) or in bulk per endpoint (`POST /admin/webhooks/{id}/redeliver-failed`), each replay starting a fresh retry budget and writing a `WEBHOOK_REDELIVERED` audit entry ([#28](https://github.com/gjovanovicst/golang-auth-api/issues/28)).
- **Per-endpoint webhook retry policy** — an endpoint now carries `max_attempts` (1–10), `request_timeout_seconds` (1–60), `backoff` (`exponential`, `linear`, `fixed`) and `retry_disabled`, editable in the Admin GUI and through the admin/app API; the defaults (5 attempts, 10 s, exponential) reproduce the previous behaviour. A delivery that exhausts its budget is marked `dead_letter` instead of silently losing its schedule ([#27](https://github.com/gjovanovicst/golang-auth-api/issues/27)).

### Fixed
- **`make setup-admin` output and failure modes** — `cmd/setup` connects with a silent GORM logger, so prompts and results are no longer buried under hundreds of AutoMigrate SQL lines. Every terminal state prints one `setup:` line, refusals exit non-zero, and a run that cannot prompt (no TTY) errors instead of silently cancelling; an existing username in non-interactive mode reports how to overwrite it. `GORM_LOG_LEVEL` (`silent`, `error`, `warn`, `info`) selects the GORM log level for the API too ([#41](https://github.com/gjovanovicst/golang-auth-api/issues/41)).
- **App-scoped delivery history route** — `GET /app/{id}/webhooks/{endpoint_id}/deliveries` was documented and parsed `endpoint_id`, but the route was registered without the path parameter, so every call answered `400 Invalid endpoint ID`. The route now carries the parameter ([#28](https://github.com/gjovanovicst/golang-auth-api/issues/28)).

### Security
- **Webhook signing secrets are encrypted at rest** — `webhook_endpoints.secret_enc` now holds AES-256-GCM ciphertext with a `secret_key_version`, instead of the plaintext `whsec_…` value in `secret`. Existing plaintext rows are encrypted by an idempotent backfill at startup; the API refuses to start when `WEBHOOK_SECRET_ENCRYPTION_KEY` is missing while encrypted rows exist, and endpoint creation fails closed without a key. Adds `POST /admin/webhooks/{id}/rotate` to issue a new secret and show it once ([#26](https://github.com/gjovanovicst/golang-auth-api/issues/26)).

## [1.0.0] - 2026-11-24

### Security
- **bcrypt cost 12 for admin passwords and OIDC client secrets** — admin password changes (`internal/admin`) and OIDC client-secret generation (`internal/oidc`) now hash with bcrypt cost 12 instead of `bcrypt.DefaultCost` (10), matching the rest of the codebase (`bcryptCost` in `internal/user` and `cmd/setup`) and the policy documented in `SECURITY.md`. Existing cost-10 hashes still verify, so no migration is required. Thanks to [@saaa99999999](https://github.com/saaa99999999) for the report and fix ([#16](https://github.com/gjovanovicst/golang-auth-api/pull/16)).

- **OAuth state hardened** — social login and account-linking `state` tokens are now HMAC-SHA256 signed, expire after 10 minutes, can be redeemed exactly once and are bound to the initiating browser with an `HttpOnly` cookie. Closes a state-forgery path in the account-linking flow where a tampered `user_id` could attach an attacker's social account to another user and take over the account (CWE-639), plus state replay and login CSRF ([#17](https://github.com/gjovanovicst/golang-auth-api/pull/17)). Thanks to Rathnadeepan (HotWater) for the responsible disclosure.

### Added — Per-application customization

The "Planned — Application-Level Customization" items are available in the application
model and Admin GUI; documented here to close them out:

- **Login page branding per app** — `login_logo_url`, `login_display_name`,
  `login_primary_color`, `login_secondary_color` and `login_theme` on the `Application`
  model (`pkg/models/application.go`), editable in the Admin GUI application form, exposed
  publicly via `GET /app-config/:app_id`, and applied to the hosted OIDC pages
  (`oidc_login.tmpl`, `oidc_consent.tmpl`, `oidc_logout.tmpl`, `oidc_error.tmpl`).
- **Password policies per app** — `pw_min_length`, `pw_max_length`, `pw_require_upper`,
  `pw_require_lower`, `pw_require_digit`, `pw_require_symbol`, `pw_history_count` and
  `pw_max_age_days`, enforced by `ValidatePasswordPolicy`, `CheckPasswordHistory` and
  `IsPasswordExpired` on registration, password reset and password change
  (`internal/user/password_policy.go`).
- **Token TTLs per app** — `access_token_ttl_minutes` and `refresh_token_ttl_hours`,
  resolved by `ResolveTokenTTLs` and applied to password login, refresh-token rotation,
  social login, 2FA verification, passkey login, SSO and OIDC token issuance.

### Added — SMS-based multi-factor recovery

- **`POST /2fa/sms/recovery/send`** — sends a one-time recovery code to the user's verified
  phone number during login, as a fallback when the primary 2FA method (e.g. a TOTP
  authenticator app) is unavailable. Gated by the application's `sms_2fa_enabled` switch, a
  configured SMS provider, 2FA being active on the user and a verified phone number.
- **`POST /2fa/login-verify`** accepts `method: "sms_recovery"` to redeem that code
  (5-minute TTL, single-use, constant-time comparison).
- The `/login` 2FA challenge response now includes `sms_recovery_available` so clients can
  offer the fallback only when it can actually work.
- Recovery-code usage is logged as `RECOVERY_CODE_USED` with `details.method = "sms_recovery"`.

### Added — Public documentation site

- **Static documentation site** (`site/`) — product landing page, a task-oriented user
  guide in `docs/user/` (start → integrate → deploy) and an API reference generated from
  `docs/swagger.json`. The generator (`scripts/build_user_docs.py`) has no third-party
  dependencies and runs offline.
- **`make docs-site`** builds the site; **`make site-serve`** previews it at
  <http://localhost:4173>.
- **GitHub Pages deployment** via `.github/workflows/pages.yml`, gated by the
  `PAGES_ENABLED` repository variable so it stays inert until Pages is enabled.
- **Real admin GUI screenshots** captured at 2× and exported as 720/1440/2880 WebP
  variants, with an in-page lightbox; the pipeline is documented in `site/README.md`.

---

## [1.0.0-alpha.7] - 2026-04-01

### Added

#### Session Groups
- **Cross-application session groups** — group multiple applications under a named session group so that a single authentication event is valid across all apps in the group (similar to Google's cross-product SSO)
- New models: `SessionGroup` and `SessionGroupApp` (`pkg/models/session_group.go`); a session group belongs to a tenant, an application can belong to at most one group
- **`GlobalLogout` flag** — when `true`, logging out of (or expiry of a session in) any app in the group immediately revokes the user's sessions in all other apps of the group
- New package: `internal/sessiongroup/` with two components:
  - `revoke.go` — shared group-wide session revocation utility (used by both logout and expiry detection)
  - `expiry.go` — real-time session expiry detection via Redis keyspace notifications (`REDIS_NOTIFY_KEYSPACE_EVENTS=Ex`) with a configurable periodic fallback scanner
- Admin API CRUD endpoints for session group management
- Admin GUI **Session Groups** page (create, edit, delete, manage member apps)
- New env vars for expiry detection (see Configuration section below)
- Docker Compose `redis` service updated with `--notify-keyspace-events Ex` for out-of-the-box real-time expiry support
- New documentation: `docs/session-group-expiry.md`

#### New environment variables — Session Groups

| Variable | Default | Description |
|---|---|---|
| `REDIS_NOTIFY_KEYSPACE_EVENTS` | _(unset)_ | Set to `Ex` to enable Redis expired-key events for real-time expiry detection |
| `SESSION_GROUP_EXPIRY_REVOCATION_ENABLED` | `true` | Enable/disable expiry-triggered group-wide session revocation |
| `SESSION_GROUP_EXPIRY_SCAN_INTERVAL` | `5m` | Fallback periodic scan interval when keyspace notifications are not available |
| `SESSION_GROUP_KEYSYSPACE_NOTIF_ENABLED` | `true` | Enable/disable the keyspace notification listener |

#### CodeMirror Email Template Editor
- **Rich HTML editor** in the Admin GUI email template editor, powered by CodeMirror 6
- Syntax highlighting, line numbers, and bracket matching for HTML email templates
- **Template variable hinting** — inline autocomplete for all available email template variables (e.g. `{{.VerifyURL}}`, `{{.UserName}}`)
- **Popup editor window** — a dedicated full-screen editor window (`email_template_editor_window.tmpl`) for distraction-free editing
- Download helper scripts for CodeMirror assets:
  - `scripts/download-codemirror-assets.sh` (Linux/macOS)
  - `scripts/download-codemirror-assets.bat` (Windows)

#### OIDC Cross-App Session Revocation on Logout
- `POST /oidc/:app_id/end_session` now triggers group-wide session revocation when the application belongs to a session group with `GlobalLogout=true`
- Consistent behavior between standard logout (`POST /logout`) and OIDC RP-initiated logout

#### CORS Configuration via Admin GUI
- CORS allowed origins are now configurable through the Admin GUI **Settings** page, eliminating the need to restart the server for origin changes
- Settings are resolved with the existing 3-tier precedence: environment variable → database → built-in default

#### Social Users: Set Initial Password
- Social-only users (registered exclusively via OAuth2) can now set a local password via `PUT /profile/password` without providing a current password (since none exists)
- Enables hybrid authentication for users who originally signed up through social login

#### Enhanced Email Verification for Social Login Re-registration
- When a user attempts to re-register with an email already associated with a social account but not yet verified, the pending email verification is now re-triggered automatically
- Improves UX for users who signed up via social login and later try the email/password flow

#### Admin GUI: SMS 2FA and Trusted Device Form Data
- SMS 2FA configuration options and trusted device management are now correctly included in Admin GUI form submissions (previously missing from `formData`)

### Fixed

- **Trusted devices list** — the `GET /2fa/trusted-devices` endpoint (and its admin counterpart) now filters out expired trusted devices; only active, non-expired devices are returned
- **Change password: current password optional** — `PUT /profile/password` no longer requires the `current_password` field when the user has no local password set (social-only accounts); fixes a 422 validation error that prevented social users from ever setting a password
- **RBAC member role: settings permissions** — the system `member` role was missing `settings:read` and `settings:write` permissions, causing 403 errors on all 2FA self-service endpoints (TOTP setup, email 2FA, SMS 2FA, backup email, passkeys, trusted devices, phone management); SQL migration `20260317_add_settings_permissions_to_member.sql` grants these permissions to the `member` role in every existing application

### Security

- **CWE-269: API key empty scope privilege escalation (fix, closes #13)** — `HasScope()` in `internal/middleware/scope.go` previously treated a DB-backed API key with an empty scope list as fully permissive, effectively granting admin-level access to any key with no scopes configured. The scope check now **denies by default** when the granted scope list is empty. To grant unrestricted access to a DB-backed key, the key must explicitly include the `"*"` scope. The static `ADMIN_API_KEY` environment variable remains unconditionally permissive and is unaffected by this change.

  > **Action required for existing installations:** Any DB-backed API key that was intentionally created without scopes to obtain full access must be updated — add the `"*"` scope or the specific scopes it needs via the Admin GUI or API.

  Credit: **tinokyo** ([@Tinocio](https://github.com/Tinocio)) — thank you for the detailed responsible disclosure including root cause analysis, proof of concept, and suggested fix.

### Style

- Dark mode table row styles improved for better visibility across all Admin GUI pages

---

## [1.0.0-alpha.6] - 2026-03-15

### Added

#### OpenID Connect (OIDC) Provider
- **Full OIDC provider** — the API can now act as a standards-compliant OIDC identity provider (opt-in via `OIDC_ENABLED=true`)
- Discovery document: `GET /.well-known/openid-configuration` (global redirect) and `GET /oidc/:app_id/.well-known/openid-configuration`
- JWKS endpoint: `GET /oidc/:app_id/.well-known/jwks.json`
- Authorization endpoint with login/consent UI: `GET /oidc/:app_id/authorize`, `POST /oidc/:app_id/authorize`
- Token endpoint (authorization_code, client_credentials, refresh_token grants): `POST /oidc/:app_id/token`
- UserInfo endpoint: `GET|POST /oidc/:app_id/userinfo`
- Token introspection: `POST /oidc/:app_id/introspect`
- Token revocation: `POST /oidc/:app_id/revoke`
- End session (RP-initiated logout): `GET|POST /oidc/:app_id/end_session`
- Admin API for OIDC client management: `POST|GET|PUT|DELETE /admin/oidc/apps/:id/clients`, plus secret rotation
- Admin GUI pages for managing OIDC clients (create, edit, delete, rotate secret)
- New models: `OIDCClient` (`pkg/models/oidc_client.go`), `OIDCAuthCode` (`pkg/models/oidc_auth_code.go`)
- New DTOs: `pkg/dto/oidc.go`
- New domain package: `internal/oidc/` (handler, service, repository, id\_token, keys)
- New env vars: `OIDC_ENABLED`, `PUBLIC_URL`, `OIDC_ID_TOKEN_EXPIRATION_MINUTES`, `OIDC_AUTH_CODE_EXPIRATION_MINUTES`
- SQL migration: `20260306_add_oidc.sql`
- Supports scopes: `openid`, `profile`, `email`, `roles`, `offline_access`; PKCE (S256); RS256 signed ID tokens

#### Webhook System
- **Event-driven webhooks** — applications can register HTTPS endpoints to receive real-time event notifications
- Events delivered: `user.registered`, `user.verified`, `user.login`, `user.password_changed`, `2fa.enabled`, `2fa.disabled`, `social.linked`, `social.unlinked`
- Delivery queue with async background dispatcher, automatic retries, and per-delivery status tracking
- Admin API: `GET|POST /admin/webhooks`, `GET|POST /admin/webhooks/apps/:app_id`, `PUT /admin/webhooks/:id/toggle`, `DELETE /admin/webhooks/:id`, plus delivery history endpoints
- App-scoped API: `GET|POST|PUT|DELETE /app/:id/webhooks`, `GET /app/:id/webhooks/deliveries`
- Admin GUI Webhooks page (create, toggle, delete, view delivery history)
- New models: `WebhookEndpoint` (`pkg/models/webhook_endpoint.go`), `WebhookDelivery` (`pkg/models/webhook_delivery.go`)
- New DTOs: `pkg/dto/webhook.go`
- New domain package: `internal/webhook/` (handler, service, repository)
- SQL migration: `20260305_add_webhooks.sql`

#### Brute-Force Protection
- **Account lockout** — after configurable failed login attempts, accounts are temporarily locked with progressive backoff
- **CAPTCHA trigger** — after N failures, a CAPTCHA challenge is required before the next attempt
- Admin GUI: unlock button on User detail page (`PUT /gui/users/:id/unlock`)
- Admin API: configurable per-application settings via `20260305_add_app_bruteforce_settings.sql` migration
- New package: `internal/bruteforce/` (service, captcha)
- Login failure reasons tracked in Prometheus metrics (`auth_login_failure_total` with `reason` label)

#### GeoIP Service and IP Access Rules
- **IP-based access control** — allow or block login attempts by CIDR range or country code, per application
- Uses MaxMind GeoLite2 database for country/city resolution (gracefully disabled when `GEOIP_DB_PATH` is not set)
- Admin API: `GET|POST|PUT|DELETE /admin/apps/:id/ip-rules`, `GET /admin/apps/:id/ip-rules/:rule_id`, `POST /admin/apps/:id/ip-rules/check`
- Admin GUI IP Rules page (create, edit, delete, test access)
- Anomaly detection enhanced: new IP addresses now resolve to city/country and trigger notification emails
- New model: `IPRule` (`pkg/models/ip_rule.go`)
- New DTOs: `pkg/dto/ip_rule.go`
- New package: `internal/geoip/` (service, ip\_rules repository/evaluator)
- New env var: `GEOIP_DB_PATH` (optional — path to MaxMind `.mmdb` file)

#### Health Check and Prometheus Metrics
- `GET /health` — checks PostgreSQL, Redis, and SMTP connectivity with latency; returns 200 when healthy, 503 when any component is down
- `GET /metrics` — Prometheus exposition format; requires Admin API Key
- Metrics tracked: `http_requests_total`, `http_request_duration_seconds`, `auth_login_success_total`, `auth_login_failure_total`, `auth_register_total`, `auth_logout_total`, DB connection pool gauges, `active_sessions_total`
- `PrometheusMiddleware` instruments every HTTP request automatically
- Admin GUI Monitoring page with live health and metrics summary
- New package: `internal/health/` (handler)
- New DTOs: `pkg/dto/health.go`

#### SMS Two-Factor Authentication
- **SMS-based 2FA** via Twilio — users can receive one-time codes by SMS as a second factor
- New endpoints: `POST /2fa/sms/enable` (protected), `POST /2fa/sms/resend` (public, during login)
- Phone number management: `POST /phone` (add), `POST /phone/verify`, `DELETE /phone`, `GET /phone/status`
- New package: `internal/sms/` (sender interface, Twilio implementation)
- New env vars: `SMS_PROVIDER` (`"twilio"` or empty to disable), `SMS_TWILIO_ACCOUNT_SID`, `SMS_TWILIO_AUTH_TOKEN`, `SMS_TWILIO_FROM_NUMBER`
- Graceful degradation: SMS is silently disabled when `SMS_PROVIDER` is not set

#### Backup Email Two-Factor Authentication
- Users can register a secondary email address as a 2FA fallback channel
- New endpoints: `POST /2fa/backup-email` (add), `DELETE /2fa/backup-email` (remove), `GET /2fa/backup-email/status`, `POST /2fa/backup-email/enable`, `POST /2fa/backup-email/disable`, `GET /2fa/backup-email/verify`, `POST /2fa/backup-email/resend`
- Admin GUI My Account: manage backup email for admin accounts
- SQL migration: `20260309_seed_backup_email_verification_type.sql`

#### Trusted Device Management
- **"Remember this device"** — users can mark a device as trusted to skip 2FA for a configurable period
- New endpoints: `GET /2fa/trusted-devices`, `DELETE /2fa/trusted-devices/:id`, `DELETE /2fa/trusted-devices` (revoke all)
- Admin API: `GET|DELETE /admin/users/:id/trusted-devices`, `DELETE /admin/users/:id/trusted-devices/:device_id`
- Admin GUI: trusted device list on User detail page, My Account page for admin self-management
- New model: `TrustedDevice` (`pkg/models/trusted_device.go`)
- New repository: `internal/twofa/trusted_device_repository.go`

#### Activity Log Export
- `GET /activity-logs/export` — export the authenticated user's logs (CSV)
- `GET /admin/activity-logs/export` — export all users' logs (CSV, admin-only)
- `GET /gui/logs/export` — export from admin GUI

#### User Import/Export
- `GET /admin/users/export` — export user list as CSV
- `POST /admin/users/import` — bulk import users from CSV/JSON
- Admin GUI: export button and import modal on Users page
- New DTO: `pkg/dto/user_import.go`
- New helper: `internal/user/import.go`

#### API Key Scopes and Usage Tracking
- API keys now support granular permission **scopes** to limit which endpoints a key can access
- **Usage tracking**: every API key request is recorded in `api_key_usages` table; viewable on a per-key usage page in the Admin GUI
- **Expiry notification service**: background service emails admins when API keys are nearing expiration
- New model: `ApiKeyUsage` (`pkg/models/api_key_usage.go`)
- New service: `internal/admin/apikey_notification.go`
- SQL migrations: `20260305_add_api_key_scopes_columns.sql`, `20260305_create_api_key_usages.sql`, `20260305_seed_api_key_expiring_soon_email_type.sql`

#### Available 2FA Methods Endpoint
- `GET /2fa/methods` — public endpoint returning the 2FA methods enabled for the current application; used by login UI to show available options

#### App-Config Endpoint
- `GET /app-config/:app_id` — returns the public login configuration for an application (enabled auth methods, feature flags); used by frontend login/register UI without authentication

#### Configurable Email Action Link Paths
- Per-application configuration for the path segments used in email action links (verify email, password reset, magic link)
- SQL migration: `20260314_add_app_link_paths.sql`

#### Application-Level 2FA Enforcement
- Applications can now enforce 2FA for all users via a feature flag
- SQL migration: `20260310_add_two_fa_previous_method.sql` — tracks the previous 2FA method when switching methods

#### Application Customization
- New per-application customization fields (frontend URL, branding hints)
- SQL migration: `20260311_add_app_customization.sql`

#### Security Email Types
- Seeded new security-related email types: anomaly notifications (new device login, suspicious activity)
- SQL migrations: `20260305_seed_security_email_types.sql`, `20260305_seed_api_key_expiring_soon_email_type.sql`

#### Anomaly Notification Emails
- When anomaly detection fires, the system now sends email notifications to the affected user
- Two email types: `new_device_login` and `suspicious_activity`
- Wired via callback from log service to email service in `main.go`

#### OIDC Login Activity Logging
- Successful OIDC logins are recorded in the activity log with `OIDC_LOGIN` event type

### Changed

#### 2FA Method Switching
- Previous 2FA method is preserved in `two_fa_previous_method` field when a user switches methods, enabling smoother recovery flows

#### Session Management Enhancement
- Sessions now track a `status` field for richer state management (active, revoked, expired)
- User token blacklist is cleared when a new session starts (prevents stale blacklist entries from blocking valid new sessions)

#### Middleware
- `middleware.Scope()` added for API key scope validation on app-scoped routes
- Rate limits added for OIDC endpoints (`OIDCAuthorizeRateLimit`, `OIDCTokenRateLimit`, `OIDCUserInfoRateLimit`, `OIDCIntrospectRateLimit`, `OIDCRevokeRateLimit`)
- Rate limits added for 2FA SMS and backup-email resend endpoints

#### Admin GUI Expansion
- New pages: **Monitoring** (health check + Prometheus metrics summary), **Webhooks**, **OIDC Clients**, **IP Rules**, **API Key Usage**
- Users page: unlock button for brute-force-locked accounts, trusted device management per user
- My Account page: backup email management, trusted device management
- Dashboard: activity chart updated

### Fixed
- Session: clearing the token blacklist on new session creation prevents a race condition where a fresh token was incorrectly rejected after logout followed by immediate re-login

---

## [1.0.0-alpha.5] - 2026-03-03

### Added

#### WebAuthn / Passkeys
- **Full FIDO2/WebAuthn passkey support** — Registration, two-factor authentication, and passwordless login
- New endpoints: `POST /passkey/register/begin|finish`, `GET /passkeys`, `PUT /passkeys`, `DELETE /passkeys`, `POST /2fa/passkey/begin|finish`, `POST /passkey/login/begin|finish`
- New model: `WebauthnCredential` (`pkg/models/webauthn_credential.go`)
- New DTOs: `pkg/dto/webauthn.go` (passkey list, rename, delete, registration/login options)
- New configuration: `WEBAUTHN_RP_ID`, `WEBAUTHN_RP_NAME`, `WEBAUTHN_RP_ORIGINS` environment variables
- New domain package: `internal/webauthn/` (handler, service, repository, config)

#### Role-Based Access Control (RBAC)
- **Per-application roles, permissions, and user-role assignments** via admin API
- Admin endpoints: `POST/GET /admin/rbac/roles`, `PUT/DELETE /admin/rbac/roles/:id`, `POST/GET /admin/rbac/permissions`, `PUT/DELETE /admin/rbac/permissions/:id`, `POST/GET/DELETE /admin/rbac/user-roles`
- Default system roles seeded on migration: `admin` and `member`
- JWT tokens now include `roles` claim (array of role names per application)
- New models: `Role`, `Permission`, `UserRole` (`pkg/models/role.go`)
- New DTOs: `pkg/dto/rbac.go`
- New domain package: `internal/rbac/` (handler, service, repository)
- SQL migrations: `20260301_add_rbac.sql`, `20260301_seed_rbac_defaults.sql`, `20260302_backfill_member_role.sql`

#### Session Management
- **List and revoke active sessions** for authenticated users
- New endpoints: `GET /sessions` (list active sessions), `DELETE /sessions/:id` (revoke one), `DELETE /sessions` (revoke all)
- New DTOs: `pkg/dto/session.go`
- New domain package: `internal/session/` (handler, service)

#### Magic Link Login
- **Passwordless login via email magic link** for both users and admin accounts
- New endpoints: `POST /magic-link/request`, `POST /magic-link/verify`
- Per-application setting: `magic_link_enabled` (opt-in via Admin API)
- Admin GUI magic link login support
- New environment variable: `ADMIN_URL` (base URL for magic link emails)
- SQL migrations: `20260303_add_admin_magic_link.sql`, `20260303_add_magic_link_settings.sql`, `20260303_seed_magic_link_email_type.sql`

#### Social Account Linking
- **Link and unlink social accounts** to/from existing authenticated users
- New endpoints: `GET /profile/social-accounts`, `DELETE /profile/social-accounts`, `/auth/{provider}/link`, `/auth/{provider}/link/callback` (for Google, Facebook, GitHub)
- Admin GUI social account unlink support on My Account page

#### Resend Email Verification
- New endpoint: `POST /resend-verification` — Resend the email verification link for unverified users

#### Admin GUI Expansion
- **New admin pages**: Roles, Permissions, User Roles, Sessions, My Account
- **My Account page**: Passkey management (register/rename/delete), magic link toggle, 2FA settings, social account unlinking
- **Login page enhancements**: Passkey login option, magic link login option (in addition to password)
- **HTMX sidebar navigation**: Improved admin GUI layout with HTMX-powered sidebar and page containers

#### Admin Email Login
- Admin accounts now support an `email` field and login by email (in addition to username)

### Changed

#### Auth Middleware Hardening
- Auth middleware now validates session existence in Redis on **every authenticated request**
- Revoked or expired sessions are immediately rejected even if the JWT token is still valid
- Improves security by ensuring session revocation takes effect instantly

#### Application Model
- New feature flag fields on `applications` table: `passkey_2fa_enabled`, `passkey_login_enabled`, `magic_link_enabled`, `email_2fa_enabled`, `two_fa_methods`
- All fields managed by GORM AutoMigrate (no manual SQL migration needed)

#### Admin Account Model
- New fields: `email`, `two_fa_enabled`, `two_fa_method`, `two_fa_secret`, `two_fa_recovery_codes`, `magic_link_enabled`

#### JWT Claims
- JWT access tokens now include a `roles` array claim containing the user's role names for the current application

#### New Activity Log Event Types
- Passkey events: `PASSKEY_REGISTER`, `PASSKEY_DELETE`, `PASSKEY_LOGIN`
- Magic link events: `MAGIC_LINK_REQUESTED`, `MAGIC_LINK_LOGIN`, `MAGIC_LINK_FAILED`
- Email events: `EMAIL_VERIFY_RESEND`
- Social linking events: `SOCIAL_ACCOUNT_LINKED`, `SOCIAL_ACCOUNT_UNLINKED`
- All new events default to **Informational** severity with standard retention policies

## [1.0.0-alpha.4] - 2026-02-21

### Added

#### Admin GUI (Stories 1-12)
- **Admin GUI Dashboard** — Full-featured web-based admin panel served at `/gui/*` from the same binary
- **CLI Admin Setup** — `cmd/setup/main.go` interactive wizard for creating the initial admin account with bcrypt-hashed password
- **Session-Based Authentication** — Redis-backed sessions with secure cookies (SameSite=Strict, HttpOnly, Secure)
- **CSRF Protection** — Token-based CSRF middleware for all GUI mutation endpoints
- **Dashboard Page** — Overview with tenant/app/user/log counts and recent activity
- **Tenant Management** — Full CRUD with HTMX single-page interactions, paginated list
- **Application Management** — Full CRUD with tenant filter dropdown, paginated flat list
- **OAuth Config Management** — Full CRUD with provider dropdown, inline enable/disable toggle, secret masking
- **User Management** — Read-only user list with search, inline detail panel, active/inactive toggle with token revocation
- **Activity Log Viewer** — Read-only with multiple filters (event type, severity, app, date range, email search), inline detail panel
- **API Key Management** — Admin-level and per-application API keys with SHA-256 hashed storage, key shown once at creation, revoke/delete support
- **Settings Management** — Accordion-based settings page with lazy-loaded sections, per-setting inline save/reset, registry-based architecture
- **Embedded Static Assets** — Bootstrap 5 CSS/JS, HTMX, Bootstrap Icons all embedded via `go:embed`
- **Go Template Engine** — Custom `gin.HTMLRender` implementation with layout/partial composition

#### New Middleware
- **GUI Auth Middleware** (`internal/middleware/gui_auth.go`) — Session-based authentication for GUI routes
- **CSRF Middleware** (`internal/middleware/csrf.go`) — CSRF token validation for GUI mutations
- **Admin Auth Middleware** (`internal/middleware/admin_auth.go`) — Database-backed API key authentication for `/admin/*` routes
- **App API Key Middleware** (`internal/middleware/app_api_key.go`) — Per-application API key validation (available for future use)
- **Security Headers Middleware** (`internal/middleware/security_headers.go`) — X-Frame-Options, CSP, HSTS, Permissions-Policy, and more
- **Generic Rate Limit Middleware** (`internal/middleware/rate_limit.go`) — Configurable per-route rate limiting with Redis + in-memory fallback

#### New Models & Migrations
- **AdminAccount Model** (`pkg/models/admin_account.go`) — Admin user accounts with bcrypt password hash
- **SystemSetting Model** (`pkg/models/system_setting.go`) — Key-value settings with DB override support
- **ApiKey Model** (`pkg/models/api_key.go`) — Admin and per-app API keys with SHA-256 hash, prefix/suffix display
- **Database Migrations** for admin accounts, system settings, and API keys tables

#### New API Endpoints (GUI)
- `GET /gui/login` — Login page
- `POST /gui/login` — Authenticate admin
- `POST /gui/logout` — End admin session
- `GET /gui/dashboard` — Dashboard with stats
- `GET/POST/PUT/DELETE /gui/tenants/*` — Tenant CRUD
- `GET/POST/PUT/DELETE /gui/apps/*` — Application CRUD
- `GET/POST/PUT/DELETE /gui/oauth/*` — OAuth config CRUD with toggle
- `GET /gui/users/*` — User list, detail, search, toggle active
- `GET /gui/logs/*` — Activity log viewer with filters
- `GET/POST/PUT/DELETE /gui/api-keys/*` — API key management
- `GET/PUT/DELETE /gui/settings/*` — Settings management

### Changed

#### Security Hardening (Story 13)
- **JWT Secret Validation** — `log.Fatalf` if `JWT_SECRET` is empty or less than 32 bytes; lazy initialization via `sync.Once`
- **JWT Token Type Claim** — Added `type` field to JWT claims (`"access"` or `"refresh"`); auth middleware rejects refresh tokens used as access tokens; backward compatible with legacy tokens
- **Password Hashing** — bcrypt cost increased from default (10) to 12 for all password operations
- **CSRF Comparison** — Changed from `==` to `crypto/subtle.ConstantTimeCompare` to prevent timing attacks
- **Cookie Security** — Admin session cookies now use `SameSite=Strict` via `http.SetCookie`
- **CORS Production Safety** — Localhost origins removed from CORS allowlist in release mode; warning logged if `FRONTEND_URL` is empty
- **Password Max Length** — Added `max=128` validation to all 7 password fields across 6 DTOs to prevent bcrypt DoS
- **Error Message Sanitization** — Replaced 6 instances of `err.Error()` leaking internal details in social handler with generic messages
- **Debug Print Removal** — Removed 9 `fmt.Print`/`fmt.Println` debug statements from user, email, and 2FA services
- **SQL Injection Fix** — Fixed `INTERVAL '? days'` (non-parameterized) to `INTERVAL '1 day' * ?` in log cleanup
- **Rate Limiting** — Applied rate limits to 6 public endpoints: `/register` (3/min), `/login` (5/min + lockout), `/refresh-token` (10/min), `/forgot-password` (3/min), `/reset-password` (5/min), `/2fa/login-verify` (5/min + lockout)
- **Security Headers** — Added global middleware: X-Frame-Options (DENY), X-Content-Type-Options (nosniff), Referrer-Policy, CSP (route-aware: strict for API, relaxed for GUI), HSTS (conditional on TLS)

#### Architecture
- **Shared Constants** — Moved session/context keys, cookie helpers, and interfaces to `web/context_keys.go` to resolve import cycles
- **SessionValidator Interface** — `web.SessionValidator` implemented by `AccountService` for middleware decoupling
- **ApiKeyValidator Interface** — `web.ApiKeyValidator` implemented by admin `Repository` for middleware decoupling

#### Testing & Documentation (Story 14)
- **JWT Test Fix** — Replaced `init()` with `sync.Once` lazy initialization to fix test ordering issues
- **New Test Suites** — Rate limiter (17 tests), security headers (6 tests), DTO validation (17 tests), CSRF comparison (10 tests), error types (5 tests), API key utilities (6 tests)
- **Swagger Updates** — Added `@Failure 429` annotations to all 6 rate-limited endpoints; regenerated swagger docs

### Fixed
- **JWT init() ordering** — `init()` in `pkg/jwt/jwt.go` called `log.Fatalf` before `TestMain` could configure the secret, killing all test suites; replaced with lazy `sync.Once` initialization

### Security
- 14 security findings addressed across all severity levels (Critical, High, Medium, Low)
- Generic rate limiting with in-memory fallback protects against brute-force even when Redis is unavailable
- Security headers protect against clickjacking, MIME sniffing, and XSS

---

## [1.0.0-alpha.3] - 2026-01-19

### Pre-Release Breaking Changes — Multi-Tenancy Support

This milestone introduced **multi-tenancy** architecture, enabling the API to serve multiple tenants and applications. These changes affect API clients upgrading from earlier pre-release builds.

#### Required API Changes

**All API requests now require the `X-App-ID` header:**

```bash
# Before (alpha.1 / alpha.2)
curl -X POST /auth/register \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"secret"}'

# After (alpha.3+)
curl -X POST /auth/register \
  -H "Content-Type: application/json" \
  -H "X-App-ID: 00000000-0000-0000-0000-000000000001" \
  -d '{"email":"user@example.com","password":"secret"}'
```

**Exceptions (no `X-App-ID` required):**
- Swagger documentation endpoints (`/swagger/*`)
- Admin endpoints (`/admin/*`)
- OAuth callback endpoints (app_id in state parameter)

#### Migration Impact

**Database Schema:**
- New tables: `tenants`, `applications`, `oauth_provider_configs`
- Modified tables: `users`, `social_accounts`, `activity_logs` now include `app_id` foreign key
- Existing data automatically migrated to default tenant/application (`00000000-0000-0000-0000-000000000001`)
- Email uniqueness now scoped per application (was globally unique)

**JWT Tokens:**
- JWT tokens now include `app_id` claim
- Existing tokens issued before upgrade will be invalid
- Users must re-authenticate after migration

**OAuth Configuration:**
- OAuth provider credentials (Google, Facebook, GitHub) now configured per-application
- Use migration tool `cmd/migrate_oauth/main.go` to migrate existing credentials from environment variables to database
- Legacy environment-based OAuth config still supported for default app

### Added

#### Multi-Tenancy Architecture
- **Tenant Management**: Create and manage multiple tenant organizations via admin API
- **Application Management**: Each tenant can have multiple applications with isolated user bases
- **Per-Application OAuth**: OAuth providers (Google, Facebook, GitHub) configured per-application in database
- **Admin API Endpoints**:
  - `POST /admin/tenants` - Create tenant
  - `GET /admin/tenants` - List tenants (paginated)
  - `POST /admin/apps` - Create application
  - `GET /admin/apps` - List applications (paginated)
  - `POST /admin/oauth-providers` - Configure OAuth provider for app
  - `GET /admin/oauth-providers/:app_id` - List OAuth providers for app
  - `PUT /admin/oauth-providers/:id` - Update OAuth provider config
  - `DELETE /admin/oauth-providers/:id` - Delete OAuth provider config

#### New Middleware
- **AppID Middleware**: Validates and injects `X-App-ID` header into request context
- Query parameter fallback: `?app_id=<uuid>` supported when header not available

#### New Models
- **Tenant Model** (`pkg/models/tenant.go`): Organization-level entity
- **Application Model** (`pkg/models/application.go`): Tenant's application entity
- **OAuthProviderConfig Model** (`pkg/models/oauth_provider_config.go`): Per-app OAuth credentials

#### Migration Tools
- **Migration Script**: `migrations/20260105_add_multi_tenancy.sql` with automatic data migration
- **Rollback Script**: `migrations/20260105_add_multi_tenancy_rollback.sql` for safe rollback
- **OAuth Migration Tool**: `cmd/migrate_oauth/main.go` to migrate OAuth credentials from env to database
- **Enhanced Backup Scripts**: 
  - `scripts/backup_db.sh` (Unix/Mac)
  - `scripts/backup_db.bat` (Windows)
- **Migration Helper Scripts**:
  - `scripts/apply_pending_migrations.sh` - Apply pending migrations
  - `scripts/rollback_last_migration.sh` - Rollback last migration

#### Documentation
- **Copilot Instructions**: `.github/copilot-instructions.md` for AI-assisted development
- **Migration Documentation**: `migrations/20260105_add_multi_tenancy.md`
- **Admin API DTOs**: `pkg/dto/admin.go` with request/response structures
- **Updated Swagger**: Complete API documentation with new admin endpoints

### Changed

#### Authentication Flow
- JWT generation now includes `app_id` claim (see `pkg/jwt/jwt.go`)
- Auth middleware validates `app_id` from token against request header
- User lookup queries now scoped by `app_id`

#### Social Login
- OAuth state now includes `app_id` for callback routing
- Social account linkage scoped per application
- OAuth credentials loaded from database per-application (fallback to env vars for default app)

#### Two-Factor Authentication
- TOTP secrets and recovery codes now scoped per application
- 2FA state isolated between applications

#### User Management
- User registration scoped by `app_id`
- Email uniqueness constraint now `(email, app_id)` instead of global
- Profile endpoints return data scoped to request's `app_id`

#### Activity Logging
- All activity logs include `app_id` for audit trail segmentation
- Log queries filtered by application context

#### Testing
- All API tests updated to include `X-App-ID` header
- Test scripts (`test_api.sh`, `test_logout.sh`) updated with multi-tenancy support

#### Configuration
- Redis key prefixes now include `app_id` for session isolation
- CORS middleware allows `X-App-ID` header in requests

### Fixed
- Docker network creation documentation (`README.md`) - Added step to create shared network before starting containers

### Security
- **Data Isolation**: Complete tenant/application data isolation at database level
- **OAuth Security**: OAuth credentials stored per-application with encrypted secrets
- **JWT Claims**: App ID validation prevents cross-application token reuse
- **Index Updates**: Optimized indexes for multi-tenant queries

### Migration Guide

#### For Existing Installations (Upgrading from alpha.1/alpha.2)

**⚠️ CRITICAL: Backup your database before proceeding!**

1. **Backup Database**:
   ```bash
   make migrate-backup
   # or manually:
   pg_dump -U postgres -d auth_db > backup_$(date +%Y%m%d_%H%M%S).sql
   ```

2. **Apply Migration**:
   ```bash
   make migrate-up
   # This automatically:
   # - Creates tenants, applications, oauth_provider_configs tables
   # - Adds app_id columns to users, social_accounts, activity_logs
   # - Migrates all existing data to default tenant/app
   # - Updates indexes (email uniqueness now per-app)
   # - Records migration in schema_migrations table
   ```

3. **Migrate OAuth Credentials** (if using social login):
   ```bash
   go run cmd/migrate_oauth/main.go
   # Reads from .env and creates oauth_provider_configs entries
   # For providers: Google, Facebook, GitHub
   ```

4. **Update API Clients**:
   - Add `X-App-ID: 00000000-0000-0000-0000-000000000001` header to all requests
   - Default app ID is created automatically during migration
   - Update documentation/SDKs with new header requirement
   - Notify users to re-authenticate (existing JWTs are invalid)

5. **Test Endpoints**:
   ```bash
   # Test registration
   curl -X POST http://localhost:8080/auth/register \
     -H "X-App-ID: 00000000-0000-0000-0000-000000000001" \
     -H "Content-Type: application/json" \
     -d '{"email":"test@example.com","password":"Test123!@#"}'
   
   # Test login
   curl -X POST http://localhost:8080/auth/login \
     -H "X-App-ID: 00000000-0000-0000-0000-000000000001" \
     -H "Content-Type: application/json" \
     -d '{"email":"test@example.com","password":"Test123!@#"}'
   ```

6. **Rollback (if needed)**:
   ```bash
   # If migration fails or issues arise:
   make migrate-down
   # or manually:
   psql -U postgres -d auth_db -f migrations/20260105_add_multi_tenancy_rollback.sql
   
   # Restore from backup if necessary:
   psql -U postgres -d auth_db < backup_20260119_143022.sql
   ```

**Estimated Migration Time:**
- Small databases (<10k users): 1-2 minutes
- Medium databases (10k-100k users): 3-5 minutes
- Large databases (>100k users): 5-15 minutes

**Expected Downtime:** 5-15 minutes (application must be stopped during migration)

#### For New Installations

- Multi-tenancy enabled by default
- Default tenant and application created automatically
- Use admin API to create additional tenants/applications:
  ```bash
  # Create tenant
  POST /admin/tenants
  {"name": "Acme Corp"}
  
  # Create application
  POST /admin/apps
  {"tenant_id": "<tenant_id>", "name": "Mobile App", "description": "iOS/Android app"}
  
  # Configure OAuth for app
  POST /admin/oauth-providers
  {
    "app_id": "<app_id>",
    "provider": "google",
    "client_id": "xxx",
    "client_secret": "yyy",
    "redirect_url": "https://app.example.com/auth/google/callback",
    "is_enabled": true
  }
  ```

#### Troubleshooting

**Issue: "X-App-ID header is required" error**
- Solution: Add header to all API requests (except /swagger/* and /admin/*)
- Default app ID: `00000000-0000-0000-0000-000000000001`

**Issue: JWT tokens not working after migration**
- Solution: This is expected. Users must re-login to get new JWTs with `app_id` claim

**Issue: Social login not working**
- Solution: Run OAuth migration tool: `go run cmd/migrate_oauth/main.go`
- Or configure via Admin API: `POST /admin/oauth-providers`

**Issue: Email already exists error for different apps**
- Solution: This is correct behavior - email uniqueness is now per-app, not global

**Issue: Migration fails with foreign key error**
- Solution: Check database constraints. Rollback and restore from backup.

**Need Help?**
- See: [Pre-Release Migration Reference](docs/BREAKING_CHANGES.md) for detailed migration guide
- See: `migrations/20260105_add_multi_tenancy.md` for technical details
- Open GitHub issue with "migration-help" label

---

## [1.0.0-alpha.2] - 2024-12-04

### Added

#### CI/CD Improvements
- **GitHub Actions Workflow**: Complete CI/CD pipeline with test, build, and security-scan jobs
- **Local Testing Support**: Full compatibility with `act` for running GitHub Actions locally
- **Improved Port Configuration**: Services use non-conflicting ports (PostgreSQL: 5435, Redis: 6381) for CI
- **Smart Artifact Handling**: Conditional artifact upload/download based on environment (skips for local act runs)

#### Security Enhancements
- **Gosec Security Scanner**: Automated security scanning integrated into CI/CD
- **Nancy Vulnerability Scanner**: Optional dependency vulnerability scanning (requires authentication)
- **Security Exception Documentation**: Proper `#nosec` comments with justification for legitimate cases

#### Test Infrastructure
- **Environment Variable Support**: Tests now properly read from CI environment variables via `viper.AutomaticEnv()`
- **Redis Connection Handling**: Improved test reliability with proper Redis configuration
- **Test Coverage**: Maintained high test coverage across all components

#### Documentation
- **CI/CD Commands Section**: Added commands for running CI locally with act
- **Updated README**: Added CI/CD features to Developer Experience section
- **Installation Guide**: Added note about installing act for local CI testing

### Fixed
- Port conflicts in CI/CD workflow when running with `act` (changed from default 5432/6379 to 5435/6381)
- Test configuration to respect environment variables via `viper.AutomaticEnv()` and `viper.SetDefault()`
- Artifact operations now skip when running locally with `act` using `if: ${{ !env.ACT }}` condition
- Security scanner false positive for non-cryptographic random number usage in log sampling
- Nancy vulnerability scanner now uses `continue-on-error` to prevent CI failures when OSS Index authentication is not configured

### Changed
- CI workflow now uses different ports to avoid conflicts with local development environments
- Test setup uses `SetDefault` instead of `Set` to allow environment variable override

### Added - Professional Activity Logging System

#### Migration System & Documentation

#### Smart Logging with 80-95% Database Reduction
- **Event Severity Classification**: Events categorized as Critical, Important, or Informational
- **Intelligent Logging**: High-frequency events (TOKEN_REFRESH, PROFILE_ACCESS) disabled by default
- **Anomaly Detection**: Automatically logs unusual patterns (new IP, new device) even for disabled events
- **Automatic Cleanup**: Background service removes expired logs based on retention policies
- **Configurable Retention**: 
  - Critical events: 365 days (LOGIN, PASSWORD_CHANGE, 2FA changes)
  - Important events: 180 days (EMAIL_VERIFY, SOCIAL_LOGIN, PROFILE_UPDATE)
  - Informational events: 90 days (TOKEN_REFRESH, PROFILE_ACCESS when enabled)

#### New Configuration System
- Created `internal/config/logging.go` for centralized logging configuration
- All settings configurable via environment variables
- Event enable/disable controls per event type
- Sampling rates for high-frequency events
- Anomaly detection configuration
- Retention policies per severity level

#### Anomaly Detection Engine
- Created `internal/log/anomaly.go` for behavioral analysis
- Detects new IP addresses from user's historical patterns
- Detects new devices/browsers (user agent changes)
- Configurable pattern analysis window (default: 30 days)
- Optional unusual time access detection
- Privacy-preserving pattern storage (hashed IPs/user agents)

#### Enhanced Data Model
- Added `severity` field to activity_logs (CRITICAL, IMPORTANT, INFORMATIONAL)
- Added `expires_at` field for automatic expiration timestamps
- Added `is_anomaly` flag to identify anomaly-triggered logs
- Created composite indexes for efficient queries and cleanup
- Migration script with rollback capability

#### Comprehensive Migration System
- **[MIGRATIONS.md](docs/migrations/MIGRATIONS.md)**: User-friendly migration guide with step-by-step instructions
- **[BREAKING_CHANGES.md](docs/BREAKING_CHANGES.md)**: Breaking changes tracker with version history
- **[UPGRADE_GUIDE.md](docs/migrations/UPGRADE_GUIDE.md)**: Detailed version upgrade instructions with rollback procedures
- **[migrations/README.md](migrations/README.md)**: Developer-focused migration guide with best practices
- **[migrations/TEMPLATE.md](migrations/TEMPLATE.md)**: Standardized template for creating new migrations
- **[migrations/MIGRATIONS_LOG.md](migrations/MIGRATIONS_LOG.md)**: Historical log of all applied migrations

#### Migration Tools
- **scripts/migrate.sh**: Interactive Unix/Mac migration tool with:
  - Migration status checking
  - Automatic backups before migrations
  - Apply/rollback functionality
  - Database connection testing
- **scripts/migrate.bat**: Windows-compatible migration tool
- **Makefile targets**:
  - `make migrate` - Interactive migration tool
  - `make migrate-up` - Apply migrations
  - `make migrate-down` - Rollback migrations
  - `make migrate-status` - Check migration status
  - `make migrate-backup` - Create database backup

#### Contributor-Friendly Process
- Updated [CONTRIBUTING.md](CONTRIBUTING.md) with detailed migration guidelines
- Clear process for creating migrations with checklists
- Breaking change documentation requirements
- Testing and verification procedures
- Semver guidelines for version bumping

#### Automatic Cleanup Service
- Created `internal/log/cleanup.go` for background log deletion
- Runs on configurable schedule (default: daily)
- Batch processing to avoid database locks (default: 1000 per batch)
- Graceful shutdown handling
- Statistics tracking and manual trigger capability
- GDPR compliance support (delete user logs on request)

#### Comprehensive Documentation
- Created `docs/ACTIVITY_LOGGING_GUIDE.md` - Complete configuration guide
- Created `docs/ENV_VARIABLES.md` - All environment variables reference
- Created `docs/SMART_LOGGING_IMPLEMENTATION.md` - Implementation summary
- Created `migrations/README_SMART_LOGGING.md` - Migration instructions
- Updated `docs/API.md` with new event categorization
- Updated `README.md` with smart logging features

#### Configuration Examples
```bash
# Default behavior (zero configuration needed)
# - Critical/Important events: Always logged
# - TOKEN_REFRESH/PROFILE_ACCESS: Disabled (logged only on anomaly)
# - Automatic cleanup: Enabled (runs daily)
# - Anomaly detection: Enabled

# Optional customization via environment variables:
LOG_DISABLED_EVENTS=TOKEN_REFRESH,PROFILE_ACCESS
LOG_ANOMALY_DETECTION_ENABLED=true
LOG_RETENTION_CRITICAL=365
LOG_RETENTION_IMPORTANT=180
LOG_RETENTION_INFORMATIONAL=90
LOG_CLEANUP_ENABLED=true
LOG_CLEANUP_INTERVAL=24h
```

#### Expected Impact
- **Database Size**: 80-95% reduction in log volume
- **Performance**: Maintained (async logging) with enhanced indexes
- **Security**: Improved focus on actionable events with anomaly detection
- **Compliance**: Maintained for all critical audit requirements
- **Flexibility**: Fully configurable per deployment environment

#### Breaking Changes
- None - backward compatible with existing activity logs
- Existing logs automatically assigned severity and expiration on migration
- All existing API endpoints continue to work unchanged

#### Migration Required
- Run migration: `migrations/20240103_add_activity_log_smart_fields.sql`
- Rollback available: `migrations/20240103_add_activity_log_smart_fields_rollback.sql`
- See `migrations/README_SMART_LOGGING.md` for detailed instructions

### Added - Profile Sync on Social Login (2025-11-08)

#### Automatic Profile Synchronization
- **Profile data now automatically syncs** from social providers on every login
- System updates both `social_accounts` and `users` tables with latest provider data
- **Smart update strategy**: Only updates fields that have changed
- **Non-blocking**: Authentication succeeds even if profile update fails
- Supports all providers: Google, Facebook, GitHub

#### What Gets Synced
- Profile picture (avatar/photo URL)
- Full name, first name, last name
- Email from provider
- Locale/language preference
- Username (GitHub login, etc.)
- Complete raw provider response (JSONB)
- OAuth access token

#### Benefits
- Users see updated profile pictures immediately after changing them on social platforms
- Name changes on social accounts automatically reflected in app
- No manual sync or refresh needed
- Data stays current with social provider

#### Repository Enhancement
- Added `UpdateSocialAccount()` method to social repository
- Enables full social account record updates via GORM

#### Profile Endpoint Enhancement
- Updated `UserResponse` DTO to include all new profile fields
- Added `SocialAccountResponse` DTO for social account data
- Modified `GetUserByID` repository to preload social accounts
- Enhanced `GetProfile` handler to return complete user profile with social accounts
- Profile endpoint now returns: name, first_name, last_name, profile_picture, locale, social_accounts
- Regenerated Swagger documentation to reflect new profile structure

### Added - Social Login Data Enhancement (2025-11-08)

#### User Model Enhancements
- Added `Name` field to store full name from social login or user input
- Added `FirstName` field for first name from social login
- Added `LastName` field for last name from social login
- Added `ProfilePicture` field to store profile picture URL from social providers
- Added `Locale` field for user's language/locale preference

#### Social Account Model Enhancements
- Added `Email` field to store email from social provider
- Added `Name` field to store name from social provider
- Added `FirstName` field for first name from social provider
- Added `LastName` field for last name from social provider
- Added `ProfilePicture` field for profile picture URL from social provider
- Added `Username` field for username/login from providers (e.g., GitHub login)
- Added `Locale` field for locale from social provider
- Added `RawData` JSONB field to store complete raw JSON response from provider

#### Service Layer Enhancements
- Added `UpdateUser()` method to user repository for updating user profile data
- Enhanced Google login handler to capture: email, verified_email, name, given_name, family_name, picture, locale
- Enhanced Facebook login handler to capture: email, name, first_name, last_name, picture (large), locale
- Enhanced GitHub login handler to capture: email, name, login, avatar_url, bio, location, company
- Implemented smart profile update logic: only update user fields if currently empty when linking social accounts
- Store complete provider response in `RawData` field for all providers

#### API Changes
- Profile endpoint (`GET /profile`) now returns additional fields: name, first_name, last_name, profile_picture, locale
- Social account objects now include all new fields in responses
- No breaking changes - all new fields are optional and nullable

### Changed
- Modified social login data extraction to request extended fields from providers
- Updated Facebook Graph API call to request: `id,name,email,first_name,last_name,picture.type(large),locale`
- Enhanced social account linking to preserve and enrich existing user profile data

### Technical Details
- **Migration Method:** GORM AutoMigrate (automatic on application startup)
- **Database Impact:** Adds 5 columns to `users` table, 8 columns to `social_accounts` table
- **Backward Compatibility:** Fully backward compatible - all new fields are nullable
- **Files Modified:**
  - `pkg/models/user.go` - User model with new profile fields
  - `pkg/models/social_account.go` - Social account model with extended data fields
  - `internal/social/service.go` - Enhanced provider handlers for Google, Facebook, GitHub
  - `internal/user/repository.go` - Added UpdateUser method
  - `docs/migrations/MIGRATION_SOCIAL_LOGIN_DATA.md` - Migration documentation

### Documentation
- Added comprehensive migration documentation in `docs/migrations/MIGRATION_SOCIAL_LOGIN_DATA.md`
- Documents data flow changes, database schema updates, and testing recommendations
- Includes security considerations and rollback plan

---

## [1.0.0-alpha.1] - 2024-01-03

### Features
- User registration and authentication
- Email verification
- Password reset functionality
- Two-factor authentication (TOTP)
- Social login integration (Google, Facebook, GitHub)
- JWT-based authentication (access & refresh tokens)
- Activity logging
- Redis-based session management
- Comprehensive API documentation with Swagger






