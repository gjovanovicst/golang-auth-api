# v2.0 design — Organisation, teams and org-scoped identity

**Status:** proposed (design issue [#87](https://github.com/gjovanovicst/golang-auth-api/issues/87), v2.0 milestone)
**Date:** 2026-12-24
**Prerequisites for:** [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88) (implementation), [#89](https://github.com/gjovanovicst/golang-auth-api/issues/89) (SCIM)

This document settles the tenancy model that v2.0 is allowed to break for. It is a
decision record: the "Decision" sections are what implementation follows unless a later
PR changes this document first. It does not change code or the database.

## Decision summary

| Area | Decision |
|---|---|
| Hierarchy | **Organisation → Tenant → Application.** Teams are organisation-level member groups, not an ownership layer. |
| End-user identity | **Users become organisation-level** (one identity per email per organisation, shared across its applications). |
| `app_id` | Stops owning identity. It stays the runtime/authorisation context for an application (users need a membership; sessions, tokens, logs and settings remain app-scoped). |
| App-bound credentials | Sessions, trusted devices, passkeys and social links stay **app-scoped** (WebAuthn RP ID and OAuth client settings are per application). Password, TOTP/email 2FA, backup email and phone become **organisation-level**. |
| Admins | `AdminAccount` remains separate from end users. Existing admins become **super-admins**; new org admins are members of one or more organisations (`owner` or `admin`). |
| Teams | Organisation-level groups of end users; a team can be granted RBAC roles on applications, so members inherit that access. SCIM Groups map to teams. |
| API version | **No `/v2` prefix**: existing user and admin paths stay; `org_id` is added to tokens; breaking semantic changes are listed in `docs/BREAKING_CHANGES.md`. A path version remains available for a later wire-incompatible change. |
| Migration | One organisation per existing tenant; users merged by normalised email within the organisation; **maintenance window**; all user sessions/refresh tokens invalidated; rollback is restore-from-backup + previous binary. |
| SCIM | Org-scoped SCIM 2.0 tokens; SCIM Users → organisation users; SCIM Groups → teams; app access comes from team role assignments or direct memberships. |

## Context

Current model (v1.3):

```
Tenant (customer / "organization")
 └── Application
      ├── Users            unique per (app_id, email); password, 2FA, passkeys, social links
      ├── Roles / permissions (RBAC, per app)
      ├── API keys         app keys are app-scoped; admin keys are global
      ├── Sessions         Redis, per app
      ├── Activity logs    per app
      └── Email / webhooks / OAuth / OIDC settings (per app)
AdminAccount             global, "full system access"
Tenant → SessionGroup    cross-app SSO inside one tenant
```

There is no group of users that spans applications, no admin scoping, and the same email in
two applications is two unrelated accounts. SCIM 2.0 (workforce provisioning) and the AI
assistant's org scope both need an organisation identity and a group model. The v1.3
roadmap reserved v2.0 for exactly this: the tenancy schema changes and `app_id` stops
being the owner of a user's identity.

Goals: a durable security/billing boundary above tenants; one end-user identity per
organisation; a group model that SCIM and RBAC can use; org-scoped admins; a migration
that preserves IDs and data. Non-goals: changing the authentication methods themselves;
moving sessions or app settings to organisation scope; team-owned tenants; a billing or
pricing model; a public end-user chat (the AI assistant is admin-only, #90–#96).

## Hierarchy and terminology

```
Organisation                      security and administration boundary
 ├── Teams                        groups of members; SCIM Groups; role-grant units
 ├── Tenants                      grouping / brand / workspace (existing Tenant)
 │    └── Applications            existing Application
 └── Users (members)              organisation identities
      ├── app memberships        direct access to an application
      ├── app roles              RBAC assignments (direct, per app)
      └── team memberships       inherited access through team roles
```

- **Organisation** — the top-level boundary. Owns tenants, teams, end-user identities and
  admin membership. Everything an org admin reads or writes is constrained to one org.
- **Tenant** — unchanged in meaning for applications, session groups and deletion
  semantics; it gains `organization_id`. An organisation can own several tenants; every
  existing tenant becomes the single tenant of its own new organisation.
- **Team** — an organisation-level group of end users. Teams do **not** own tenants or
  applications; they receive RBAC roles on applications. Membership is therefore
  revocable and dynamic, which is what SCIM Groups need. Ownership stays with the
  organisation, not with a group.
- **User / member** — an organisation-level end-user identity. Application access is a
  membership (direct or inherited from a team role); authorisation for an endpoint is
  still evaluated in the application context with the same RBAC rules as today.

Teams sit *inside* the organisation, alongside tenants, not between organisation and
tenant. That is a deliberate correction of the roadmap shorthand "organisation/team model
above tenants": the organisation is above tenants; teams are an org-level group model, not
an ownership layer. See "Alternatives".

## Data model

New tables (names are the proposed mapping; final names are an implementation detail if
the constraints hold):

| Table | Columns / constraints | Purpose |
|---|---|---|
| `organizations` | `id`, `name`, `description`, timestamps | top-level boundary |
| `teams` | `id`, `organization_id` FK, `name`, `description`, timestamps; unique `(organization_id, name)` | groups of members |
| `team_members` | `team_id`, `user_id`, `added_at`; PK `(team_id, user_id)` | membership |
| `team_roles` | `team_id`, `app_id`, `role_id`, `assigned_at`; PK `(team_id, app_id, role_id)` | roles inherited by team members |
| `user_app_memberships` | `user_id`, `app_id`, `created_at`, `source` (`registration`, `admin`, `invitation`); PK `(user_id, app_id)` | direct application access |
| `user_aliases` | `old_user_id` PK, `organization_id`, `canonical_user_id`, `merged_at` | maps merged identities for history/support |
| `admin_org_memberships` | `admin_id`, `organization_id`, `role` (`owner`/`admin`), `created_at`; PK `(admin_id, organization_id)` | org-scoped admins |

Changed tables:

| Table | Change |
|---|---|
| `users` | add `organization_id` (not null, indexed); drop `app_id`; unique key becomes `(organization_id, email)` on the normalised lowercase email; keep the canonical user ID |
| `tenants` | add `organization_id` (not null, indexed) |
| `admin_accounts` | add `is_super_admin` (default true for existing rows) |
| `api_keys` | add nullable `organization_id` for admin-type keys; app keys keep `app_id`; existing admin keys stay global (super-admin) |
| `activity_logs` | add nullable `organization_id` (backfilled from app → tenant); org-level admin actions carry it and use `app_id` of the default application for the route/event |
| `roles`, `user_roles` | unchanged in shape; `user_roles.user_id` now points to an organisation user; the app check (`role.app_id == user_roles.app_id`) stays |
| `social_accounts`, `webauthn_credentials`, `trusted_devices` | unchanged; `user_id` points to the organisation user, `app_id` remains the binding scope |
| `sessions` (Redis) | unchanged keys (`app:{app}:…`); membership and org are checked at login/refresh |
| everything else (`email_*`, `webhooks`, `oauth_provider_configs`, rate-limit overrides, audit retention, AI settings) | unchanged, app- or deployment-scoped; reachable through org-scoped admin access |

Effective access to application A = direct `user_app_memberships` row **or** membership of
a team with a `team_roles` row for A. Effective permissions = direct `user_roles` ∪ roles
granted to the user's teams. Token `roles` carries the effective role names as today
(short-lived access tokens; a membership/role change revokes the affected app's sessions).

## Identity, credentials and application access

- **One identity per (org, email).** Email is normalised (trim + lowercase) and unique
  within an organisation. Registration in any application of the org resolves to that
  identity.
- **Registration** (`POST /auth/register`, `X-App-ID`): app → tenant → org.
  - No identity for the email: create the org user, the app membership, the existing
    default-role/verification flow.
  - Identity exists and is already a member: no second account; return the same generic
    "check your email" response (resend verification if unverified, otherwise a short
    notice; no account enumeration).
  - Identity exists but is not a member: do **not** create an identity or change the
    password. Send an "access to <application>" confirmation to the address; the link
    (short-lived, single-use, bound to app) adds the membership. The response is the same
    generic message. Org admins can also add a membership directly in the GUI/API (audited)
    — that is the common path.
- **Login** (`X-App-ID`): verify the org identity's password/2FA, then require an active
  membership (direct or team-derived) in that application. A correct password without
  membership returns the same generic invalid-credentials response. Tokens keep `app_id`,
  `user_id`, `session_id`, effective `roles` and gain `org_id`; refresh checks membership,
  user active state and org/app agreement.
- **2FA, password and recovery** are organisation-level: password change/reset, enabling
  or disabling 2FA, recovery codes and backup email apply to the identity across its apps.
  A password change/reset or 2FA change revokes the identity's sessions in **all** apps of
  the org (a strengthening of the current per-app behaviour).
- **Passkeys** and **social links** stay app-scoped because they depend on the app's
  WebAuthn RP ID/domain and OAuth client configuration. A user can register a passkey per
  app; the credential is tied to that app and that org identity.
- **Trusted devices** stay app-scoped (cookies are per app domain). **Sessions** stay
  app-scoped; removing an app membership revokes that app's sessions for the user. Session
  groups keep their tenant scope (cross-tenant SSO inside an org is not added in v2.0).
- **Account deletion** (`DELETE /profile`, `user:delete` in the calling app) deletes the
  org identity: all memberships, team memberships, credentials and sessions across the
  org's apps. This is a deliberate consequence of org-level identity; `BREAKING_CHANGES`
  documents it. **Admin removal** removes a membership (app access) first; deleting the
  identity is a separate, confirmed action.
- **Data export** (`GET /profile/export`, `user:read`) exports the org identity: profile,
  2FA flags, passkeys and social links per app, memberships, roles, team memberships and
  session metadata across the org's applications. Secrets are still excluded exactly as
  in v1.3.
- **User listing per app** is the union of direct members and team-derived members;
  admin user search defaults to the active org. User import creates org identities +
  memberships; an existing org email gets a membership (or an invitation, per the same
  rule) instead of a second user.
- **Webhook `user.registered`** etc. stay app-scoped. A membership added to an existing
  identity emits an app-scoped event such as `user.membership_added`; deleting an org
  identity emits `user.deleted` to every app that had the membership. Payloads gain
  `org_id` (additive).

## Admin access

- **AdminAccount stays separate** (admins are not end users). Add `is_super_admin`:
  existing admins become super-admins and keep full access.
- **Org admin membership** (`owner`/`admin`): org admins belong to one or more
  organisations. `admin` manages tenants, applications, users, roles, teams, API keys,
  logs, email and webhooks inside the org; `owner` additionally manages the organisation's
  admins/memberships and org metadata. Super-admins can do everything in every org and
  create/delete organisations.
- **GUI**: active organisation in the session; an org switcher for admins with several
  memberships (super-admins see all organisations); every list, form, HTMX fragment and
  lookup resolves through the active org. Cross-org IDs return 404 (not 403) to avoid
  disclosure. System-wide settings (AI provider, global security defaults) stay
  super-admin only.
- **Admin API**: org-scoped admin keys get `organization_id`; the static env
  `ADMIN_API_KEY` and existing DB admin keys remain global/super-admin. Org-scoped keys
  implicitly target their org and reject a conflicting `X-Organization-ID`. Super-admins
  may pass `X-Organization-ID` to scope a call; without it, reads span all organisations
  and a create that needs an owner uses the default organisation (legacy-compatible) unless
  the body/header names one. New endpoints: `/admin/organizations` (CRUD) and
  `/admin/organizations/:id/admins` (memberships), super-admin (org `owner` for their own
  org's admins).
- **Audit**: `ADMIN_ACTION` and the other activity entries stay app-scoped where an app is
  known and gain `organization_id`; org-level actions (org/team/admin membership changes)
  are written with the org id and the org's default application. Org admins only see logs
  of their org's applications plus their org-level entries. The AI assistant acts as the
  signed-in admin and therefore inherits exactly this org scope (#91–#93).

## Teams, RBAC and SCIM mapping

- Team members are organisation users; a team receives roles on applications (a team role
  assignment implies app access for its members). Removing a team membership/role removes
  inherited access and revokes that app's sessions for affected users.
- Team management is org-admin territory; assignments to applications must belong to the
  org (tenant → org check).
- **SCIM mapping** (for #89): SCIM token → one organisation; SCIM User → org identity
  (`userName` = email; active → user active); SCIM Group → team; Group membership → team
  members. App access and roles are configured in the admin GUI/API by assigning roles to
  the team; SCIM itself does not invent role mappings. `active=false` deactivates the
  identity and revokes its sessions across the org's apps; SCIM DELETE soft-deletes the
  identity (deactivates, removes app/team memberships, keeps the audit trail). Removing a
  user from a SCIM group removes the team membership and inherited access.

## API compatibility

**No `/v2` prefix.** The project's API is currently unversioned root paths; introducing a
parallel path would double the surface for a change that is mostly data- and
authorisation-level. The endpoints keep working for clients that send `X-App-ID`; tokens
gain `org_id`, and all breaking semantics are listed below and in
`docs/BREAKING_CHANGES.md`. If a later change is wire-incompatible (e.g., a token format
or response-shape break), `/v2` remains the escape hatch.

Not breaking (additive): `org_id` in access/refresh tokens (and optionally ID tokens);
`org_id` in webhook payloads; new `/admin/organizations` endpoints; new admin GUI pages;
`organization_id` on relevant API responses; new `user_aliases`/membership lookups.

Breaking:

1. **Identity scope.** Users become org-level; email is unique per organisation, not per
   application. Registering an existing org email in another app no longer creates a
   second account (invitation flow above). Accounts with the same email inside an
   organisation are merged; canonical/user IDs may change for non-canonical rows
   (alias-mapped).
2. **All user sessions and refresh tokens are invalidated** by the migration. Clients
   must re-authenticate; tokens without `org_id` are rejected.
3. **`app_id` semantics** — still required via `X-App-ID`; now a membership/authorisation
   context for an org-owned application. `roles` in tokens are effective roles
   (direct + team-inherited).
4. **Profile-level operations** (`GET/PUT /profile`, 2FA, passkeys list, `/profile/export`,
   `DELETE /profile`) operate on the org identity; deletion affects every app of the org.
   Passkeys/social links/trusted devices remain app-bound and are returned per app.
5. **Password/2FA changes** revoke sessions for the identity across all apps of the org.
6. **Admin model.** Existing admins become super-admins; admin GUI is org-scoped; admin
   API creates that need an owner require/settle an organisation context; admin API keys
   gain an optional org scope. Org admins can only see their organisation.
7. **Admin API key scope.** DB admin keys created before v2.0 are global/super-admin; new
   org-scoped keys are bound to one organisation.
8. **Schema**: users/tenants/organizations/teams/memberships/admin flags/activity org id;
   migration `2027xxxx` (implementation defines the number); no old `users.app_id`.
9. **Audit/activity**: new org id; org-level actions are visible to org admins under the
   org's applications.

Admin API legacy behaviour that stays: a super-admin request without `X-Organization-ID`
still lists all tenants/apps/users; the static env key remains full access.

## Migration plan (offline, maintenance window)

The migration is a breaking schema/identity change; there is no dual-write. Steps:

1. Announce and schedule a maintenance window; take and verify a backup (restore drill
   from the runbook). Stop writers (API down or maintenance mode).
2. DDL: create `organizations`, `teams`, `team_members`, `team_roles`,
   `user_app_memberships`, `user_aliases`, `admin_org_memberships`; add
   `tenants.organization_id`, `users.organization_id`, `admin_accounts.is_super_admin`,
   `api_keys.organization_id`, `activity_logs.organization_id`. Add indexes; drop
   `users.app_id` and its unique index only after the rewrite succeeds (same transaction
   or a guarded script; keep a pre-migration backup).
3. Organisations: for each existing tenant create an organisation (name/timestamps copied;
   the default tenant's organisation uses the deterministic default org id; other orgs get
   new UUIDs) and set `tenants.organization_id`. Existing tenant IDs, application IDs and
   all app-scoped data stay unchanged. New installs create the default organisation,
   tenant and application.
4. Users: per organisation, group users across its apps by normalised email.
   - Canonical = earliest `created_at`, tie-break lowest UUID. Reassign
     `social_accounts`, `webauthn_credentials`, `trusted_devices` to the canonical user;
     `user_roles` are deduplicated onto the canonical user (same role/app); create one
     `user_app_memberships` row for every app in which any merged row existed; set
     `users.organization_id`; write `user_aliases` for every merged non-canonical ID.
   - Merge profile fields (empty values filled from the other rows; canonical wins
     conflicts); verified flags OR-ed (email/phone/backup email); fill an empty phone or
     backup email from another row.
   - **Passwords:** if all merged rows share one hash, keep it; if they differ, set every
     merged identity's password to a random unusable value and require a reset via the
     existing forgot-password flow (email is verified), so no account silently chooses
     another account's password.
   - **2FA:** if the canonical row has none and another row has TOTP/email 2FA, copy that
     configuration and its recovery codes to the canonical row; if both have one, keep the
     canonical row's and invalidate the others' recovery codes. Never log secrets.
   - Delete the non-canonical `users` rows after all references are moved. Keep aliases for
     support/history; historical activity rows keep their old `user_id` (do not rewrite
     history).
5. Admins: set `is_super_admin=true` on all existing admin accounts; no admin org
   memberships are created (they do not need one). Existing admin sessions stay valid.
6. API keys: existing admin keys keep `organization_id=NULL` (global); app keys unchanged.
7. Activity logs: backfill `organization_id` from each log's app → tenant → org. Org-level
   actions will use the org's default app and org id.
8. Invalidate user sessions/refresh tokens (drop the Redis session indexes/keys for org
   users or rely on the new required `org_id` claim + expire; the plan is to require
   re-login). Do not touch admin sessions.
9. Verify: row counts per table, every app has a tenant with an org, every user has an org
   and membership, no duplicate (org, email), no orphaned passkeys/social/passkeys/roles,
   login works for a sample from each old app, admin retains access. Run the full test
   suite, E2E smoke, and the data-isolation matrix.
10. Cut over to the v2.0 binary; run smoke checks; lift maintenance. Keep the backup until
    the release is accepted.

**Seed/upgrade path**: new installs create the default org/tenant/app with the same
well-known IDs plus the default org; the setup CLI and migrations are extended. The
migration is implemented in #88 with a fixture test (v1.3 database → v2.0 expectations,
including a merge-conflict case) and a rollback script for the DDL.

**Rollback**: before new v2.0 writes, the migration can be reversed by running the DDL
rollback and the previous binary. After v2.0 write traffic, the supported rollback is
restore the verified backup + previous binary; this is documented in the upgrade guide
and the runbook.

## Isolation enforcement

- Organisation context is established by middleware for every request: GUI session's
  active org, org-bound admin key, or `X-Organization-ID` for a super-admin; user API
  requests derive the org from `X-App-ID` (app → tenant → org) and never from the caller.
- Admin queries go through an org-scoped repository/guard (tenant/app/user/role/key/log
  queries join or filter by org). Cross-org IDs return 404. A super-admin's "all orgs" mode
  is an explicit, logged context, not the default of an org admin key.
- User tokens carry `org_id` plus `app_id`; middleware verifies the app belongs to the
  org, the user is active, and the membership still exists on every refresh (and on the
  access-token check where the session is consulted). Team-derived access is resolved
  against current memberships/roles.
- Token/write tests: cross-org admin API (every resource), GUI fragments, user token
  org/app mismatch, removed membership, team role removal, SCIM token scope. Existing
  isolation tests are extended rather than replaced.

## SCIM mapping (detail for #89)

SCIM endpoint scope: one organisation per SCIM bearer token; token stored hashed, created
and rotated in the GUI/API by an org owner/super-admin, shown only at creation. Users:
`userName` (email) is the org identity; `emails`, `name`, `active` map to the identity;
app access comes from memberships/teams. Groups: `displayName` maps to a team; membership
changes update `team_members`; role grants on applications are admin-assigned
(`team_roles`). `active=false`: deactivate identity, revoke all org-app sessions and
trusted devices; retain memberships for reactivation. DELETE: deactivate, remove
memberships and team memberships, keep the user row (audit) — no hard delete. Standard
filter/pagination/PATCH subset and RFC 7643/7644 fixtures are in #89.

## AI assistant impact (detail for #90–#96)

- Provider settings are deployment/global settings, editable by super-admins only; org
  admins use the assistant (if enabled) within their active organisation.
- Every assistant tool runs as the signed-in admin with the active org context. Read/write
  tools call the same org-scoped services as the GUI; org admins cannot reach other orgs
  through a tool, and super-admins must pass the same org context they use in the GUI.
- Tool execution audit (`ADMIN_ACTION` with `via: ai-assistant`) carries `organization_id`;
  org-scoped admins see only their org's entries. Memory/conversation records are
  admin-scoped and may include org ids but no secrets.
- The secret-handling exclusions in #93 are unchanged: secrets stay human-only.

## Alternatives considered

1. **Keep end-user identity app-scoped; add only org-scoped admins and teams of admins.**
   Much smaller (no user merge, no re-login), but it does not deliver one identity across
   an organisation's applications, an org-level email uniqueness guarantee, or meaningful
   SCIM Groups for end users; it would require a second identity migration later. Rejected.
2. **Team as an ownership level: Org → Team → Tenant → Application.** Teams would own
   tenants and their deletion would orphan/transfer resources; SCIM Groups are dynamic and
   IdP-managed, so ownership should not depend on them. Rejected; teams grant roles on
   apps, ownership stays with the organisation.
3. **Drop the Tenant level: Organisation → Application.** Simpler hierarchy, but tenants
   already carry session groups, app grouping and compatibility; collapsing them would add
   breakage without a benefit. Rejected for v2.0 (can be revisited).
4. **Versioned `/v2` paths.** Would let old and new semantics coexist, but doubles the API
   surface and every client would still need changes for org identity and token claims.
   Deferred; breaking semantics are documented instead.
5. **Keep per-app users and add an "org profile" overlay.** Would preserve credentials per
   app but create two sources of truth for identity and complicate 2FA/sessions forever.
   Rejected.

## Review focus / risks

- **User merge is irreversible in place.** The forced re-login, forced password reset on
  conflicting hashes and the account-deletion semantics are the riskiest parts; migration
  tests must include multi-app users with different passwords/2FA/social links.
- **Scope of app-bound vs org-level credentials** is a security decision (passkeys/social
  stay app-bound; 2FA/password org-level).
- **Admins are not org users**; if admin identity should be unified with org membership
  later, that is a separate decision and would not need another schema break if the
  membership table is already separate.
- **No `/v2`** means clients that relied on per-app duplicate emails must handle the
  invitation flow and re-login; this is announced in `docs/BREAKING_CHANGES.md`.

## Follow-ups

- [#88](https://github.com/gjovanovicst/golang-auth-api/issues/88): implement this design
  (schema, migration, identity, admin scoping, GUI/API, isolation tests).
- [#89](https://github.com/gjovanovicst/golang-auth-api/issues/89): SCIM 2.0 using the
  mapping above.
- [#90](https://github.com/gjovanovicst/golang-auth-api/issues/90)–[#96](https://github.com/gjovanovicst/golang-auth-api/issues/96):
  AI assistant with org-scoped tools and audit.
- Update the v1.3-era docs (multi-tenancy hierarchy, admin GUI, upgrade guide) as part of
  the implementation; this design record is the source of truth until then.
