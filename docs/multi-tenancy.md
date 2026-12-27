# Multi-Tenancy

> **v2.0:** organisations sit above tenants and applications. End users are
> **organisation-level identities** shared by the organisation's applications, while
> sessions, tokens, passkeys, social links and application data stay application-scoped.
> The breaking identity switch landed in #88 (migrations `20261227`–`20261233`); the design
> record is [design/v2-tenancy.md](design/v2-tenancy.md) and the admin user guide is
> [Organizations](user/deploy/25-admin-gui.md#organizations-v20-foundation).

## Hierarchy

```
Organisation
 └── Tenant
      └── Application
           ├── User app access (direct membership or team role grant)
           ├── Sessions / trusted devices / passkeys / social links (app-scoped)
           ├── OAuth/OIDC configuration
           ├── Webhooks and deliveries (app-scoped, payload carries org_id)
           └── Activity logs (app-scoped rows, organisation_id stamped)

Organisation
 └── User identity (one per normalised email, organisation-wide)
      ├── Password, 2FA, backup email, phone (organisation-wide)
      ├── Application memberships (direct or team-derived)
      └── Organisation teams (members + application role grants)
```

- **One identity per (organisation, email).** Email is normalised (trim + lowercase) and
  unique inside an organisation. Applications do not own user identity.
- **Access is per application.** A user can log in to an application only while they have
  an effective membership: a direct membership or a team role grant for that application.
- **Credentials split.** Password, TOTP/email/SMS 2FA, recovery codes, backup email and
  phone are organisation-level. Passkeys, social links, trusted devices, sessions and
  OAuth/OIDC client configuration are application-level.

## Default Setup

On first installation the default tenant, application and organisation are created with:

- **Default Organisation ID:** `00000000-0000-0000-0000-000000000001`
- **Default Tenant ID:** `00000000-0000-0000-0000-000000000001`
- **Default Application ID:** `00000000-0000-0000-0000-000000000001`

## Headers and Context

- **User API requests** require `X-App-ID`. The application resolves to its tenant and
  organisation; callers never choose the organisation directly.
- **Admin API requests** use `X-Admin-API-Key`. A global (static or DB) key is a
  super-admin; an admin key with `api_keys.organization_id` is bound to that organisation.
  Super-admins may send `X-Organization-ID` (or use the sidebar organisation switcher) to
  scope an operation; a conflicting organisation returns 400, and cross-organisation
  resources return 404. Organisation-bound keys are implicit and cannot act outside their
  org.
- **Admin GUI** uses the active organisation in the admin session (`gui_active_org`);
  super-admins can switch, org admins only see organisations they belong to. The switcher
  is in the sidebar on every authenticated page; its role badge is informational and the
  Manage link opens the Organizations page for super-admins.
- **End-user tokens** carry `org_id` as well as `app_id` (and session/user/role claims).
  Tokens without `org_id` are rejected after the v2 switch. Refresh re-checks the user's
  active state, organisation/app agreement and current access.

## User Lifecycle

1. **Registration** (`POST /register`, `X-App-ID`): a new email creates the organisation
   identity, the application membership and the normal verification email. An existing
   organisation email never creates a second identity and never changes the password; the
   response is the same generic 201. If the identity already has the application, an
   unverified member gets the verification email resent; if it lacks the application, a
   single-use **app-access confirmation** link is emailed and confirming it adds the
   membership and verifies the email. Admin direct grants/team role grants are the common
   provisioning path.
2. **Login** (`POST /login`): verifies the organisation identity's password/2FA, then
   requires effective access to the application. A correct password without membership is
   the same generic invalid-credentials response.
3. **Password/2FA changes** act on the organisation identity; changing or resetting a
   password or changing 2FA revokes sessions and tokens across all of the identity's
   applications. **Account deletion** (`DELETE /profile`) removes the organisation identity
   and every membership/credential/session. Admin removal of a direct membership revokes
   only that application's access and leaves other applications and the identity intact.
4. **Data export** (`GET /profile/export`) exports the organisation identity: profile with
   `organization_id`, 2FA status, social accounts, passkeys, direct memberships, team
   memberships, role assignments (including team-derived roles) and sessions/trusted
   devices across accessible applications. Secrets are excluded.

## Admin Access

- `AdminAccount` is separate from end users. Existing admins are super-admins.
- Organisation admins are members of one or more organisations with role `owner` or
  `admin` (`admin_org_memberships`). Owners and super-admins manage org admins; the last
  owner cannot be demoted or removed. Org admins manage users, teams, roles, API keys,
  email, webhooks and logs of their active organisation; organisation CRUD and global
  registry resources stay super-admin/owner-scoped as documented in the admin guide.
- Org-bound admin keys are stored in `api_keys.organization_id` (FK `ON DELETE CASCADE`).

## Data Isolation Matrix

| Area | Scope | Enforcement |
|---|---|---|
| Organisations | Global | Org CRUD super-admin only (GUI/API); org metadata edits super-admin; delete removes memberships/org-bound keys transactionally |
| Tenants / applications / roles / RBAC | Organisation | Org context middleware + repository joins; cross-org IDs → 404; writes validated against active org |
| End-user identity (`users`) | Organisation | `organization_id NOT NULL`, unique `(organization_id, lower(email))`; registration/merge rules; `users.app_id` removed |
| User application access | Application inside org | Direct `user_app_memberships` OR team role grants; checked on token validation, session creation, refresh, admin listing/export and membership endpoints |
| Password, 2FA, recovery, backup email, phone | Organisation | Stored on the user identity; changes revoke the identity's sessions in all apps |
| Sessions / refresh tokens / trusted devices | Application | Redis session keys and trusted-device rows carry `app_id`; access checked every request/refresh; membership loss revokes that app |
| Passkeys / social links | Application | Credential/social rows carry `app_id` and reference the org identity; app RP ID/OAuth client settings remain per app |
| Teams / team role grants | Organisation | Teams belong to an org; grants reference an app and role; members inherit roles/permissions through RBAC (cached); cache/session invalidation on changes |
| Admin memberships / org-bound keys | Organisation | `admin_org_memberships` (owner/admin, last-owner guard); `api_keys.organization_id`; super-only/owner-only route guards |
| Admin GUI fragments | Organisation | `GUIOrgMiddleware` active-org cookie + membership/role checks; global pages super-only; user/team/app fragments reject foreign org resources |
| Admin API resources | Organisation (or global super) | `AdminOrgMiddleware` org-bound key/X-Organization-ID; cross-org resources 404; conflict 400; org-bound keys 403 on super-only endpoints |
| Email types / global variables | Global | Super-admin managed; app templates/SMTP/suppressions scoped to the application; org-bound keys 403 on global writes |
| Activity logs | Application + organisation | Rows carry `app_id` and `organization_id`; new logs stamped from app→tenant→org; org-scoped queries use `activity_logs.organization_id`; admin scope guards |
| Webhooks and deliveries | Application + organisation | Endpoints/deliveries scoped by app org; payload carries `app_id` and `org_id`; membership lifecycle events (`user.membership_added`, `user.membership_removed`) and `user.deleted` on identity deletion; org-bound keys limited to their org |
| User tokens | Organisation + application | `org_id` + `app_id` + user/session/roles; middleware verifies org/app agreement, active user and effective access every request |
| SCIM | Organisation | Hashed org-scoped SCIM bearer tokens (owner/super-admin GUI, super-admin API); Users→org identities; Groups→teams; deprovisioning revokes sessions/trusted devices; cross-org resource IDs return 404 |

## Migration and Rollback

Apply `20261227` through `20261233` in order during a maintenance window after a verified
backup. The breaking `20261231` migration merges duplicate identities, forces a password
reset when merged password hashes differ, remaps every user reference, writes
`user_aliases`, enforces unique organisation email and drops `users.app_id`. `20261232`
adds and backfills `activity_logs.organization_id`; `20261233` seeds the admin-editable
`app_access_confirmation` email type. Rollback of `20261231` is **restore-from-backup plus
the previous binary** — the SQL rollback script deliberately refuses to run because merged
rows cannot be reconstructed safely. Pre-v2 user tokens are rejected, so users re-login.

## Remaining v2 Work

- AI assistant issues (#90–#96).
- The admin membership API accepts super-admin/global keys and organization-bound admin
  keys acting as the owner-level credential for their own organization; org-bound keys get
  404 outside their organization, cannot create/add super-admins and retain the last-owner
  guard. Org owners also manage memberships in the GUI; issue org-bound keys only to trusted
  owners/automation. Organisation metadata editing by owners and cross-tenant SSO inside an
  org are not part of v2.0.
- SCIM supports the documented subset: `.search`, conjunction filters, PATCH and
  `If-Match`/optimistic locking are implemented; bulk, `or` filters, IdP-asserted
  role/entitlement writes and password/2FA provisioning are not supported. See the SCIM
  guide for IdP setup and limitations.
