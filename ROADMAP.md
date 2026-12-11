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

**Remaining for 1.0.0**

- ✅ Public documentation site: user guide (integrate + deploy tracks) and API
  reference built from the OpenAPI spec — <https://gjovanovicst.github.io/golang-auth-api/>
- 🚧 Release automation: signed multi-arch images, binaries with checksums,
  SBOM, release notes per tag (`docs/release-process.md`); the first stable tag is pending
- 📋 Quality gates: `make check` aggregate, OpenAPI drift check, end-to-end smoke
  test, coverage threshold
- 📋 Operations docs: runbook, upgrade guide, backup/restore procedure

## v1.1 — Integrations

- 📋 SDK/sample clients (Go, TypeScript) and a Postman/Insomnia collection
- 📋 Webhook delivery hardening: retry policy UI, dead-letter inspection, HMAC
  signature helpers in docs
- 📋 Email deliverability: bounce handling, per-app sender verification guidance
- 💡 SCIM 2.0 provisioning (users/groups) over the existing RBAC model

## v1.2 — Production hardening

Shipped in v1.1: the SDKs, the Postman collection, webhook secret encryption, retry
policies, delivery filters, the email suppression list and sender verification. v1.2 is
about the controls an operator needs once the product is in production. Everything here
ships in the same MIT-licensed build — there is no paid tier and no feature gating; the
theme names the audience, not the licence.

- 📋 Per-application rate-limit policies ([#54](https://github.com/gjovanovicst/golang-auth-api/issues/54))
- 📋 Webhook encryption-key rotation with a versioned keyring ([#55](https://github.com/gjovanovicst/golang-auth-api/issues/55))
- 📋 Delivery and abuse metrics for webhooks, email and rate limiting ([#56](https://github.com/gjovanovicst/golang-auth-api/issues/56))
- 📋 Audit retention presets and per-application retention ([#57](https://github.com/gjovanovicst/golang-auth-api/issues/57))
- 📋 OIDC client metadata import/export and key rotation runbook ([#58](https://github.com/gjovanovicst/golang-auth-api/issues/58))
- 📋 Password policy presets (NIST, PCI-DSS) ([#59](https://github.com/gjovanovicst/golang-auth-api/issues/59))
- 📋 ID-token verification in the Go and TypeScript SDKs ([#60](https://github.com/gjovanovicst/golang-auth-api/issues/60))
- 📋 Restore drill executed and recorded ([#61](https://github.com/gjovanovicst/golang-auth-api/issues/61))
- 📋 Email bounce/complaint ingestion from providers and DSN ([#49](https://github.com/gjovanovicst/golang-auth-api/issues/49))

The roadmap's earlier "audit log export" item was already delivered (admin and user
export endpoints plus the GUI export), so v1.2 keeps only the retention half.

## v2.0 — Next major

Reserved for changes that cannot be additive: token format migration, a versioned
API surface (`/v2`), or a storage schema redesign. Not designed yet.

- 💡 Organisation/team model above tenants — changes the tenancy schema and the
  meaning of `app_id`, so it belongs in a major rather than a minor.
- 💡 SCIM 2.0 provisioning, once the role model above settles.

## Patch releases

Security and correctness fixes ship as patch releases from `release/x.y` branches
using the `backport/x.y` label on the merged PR. Patch releases never contain new
features and are always documented in `CHANGELOG.md`.

## How work is tracked

- Bugs and feature requests use the issue forms in `.github/ISSUE_TEMPLATE/`.
- Labels: `area:*` (where), `p0`–`p2` (priority), `triage` → `ready` (groomed),
  `breaking`, `backport/x.y`, `skip-changelog`.
- **Milestones are releases.** One milestone per version, named `vX.Y.Z — Theme`, with
  `due_on` set to the planned tag date. The open one is
  [`v1.2.0 — Production hardening`](https://github.com/gjovanovicst/golang-auth-api/milestone/3);
  v2.0 items stay in the backlog until they are groomed into their own milestone.
- Every PR closes its issue (`Closes #N`), so the milestone burn-down is the release
  status. A milestone closes only at 100% and after `docs/releases/vX.Y.Z.md` exists.
- `CHANGELOG.md` entries cite the issue they close. The section is drafted from the
  milestone with `pwsh scripts/milestone-changelog.ps1 -Milestone "vX.Y.Z — Theme"` and
  then edited by hand.
- A change lands only through a PR that passes `Test`, `Build`, `Security Scan`
  and the `changelog` check.


