# Admin GUI

The API ships a server-rendered admin interface (HTMX, no build step) on `/gui`. It is the
fastest way to operate tenants, applications, users and email templates without writing SQL.

![Admin dashboard showing users, tenants, applications, active sessions and recent activity](../assets/screens/dashboard-1440.webp)

## Creating the first admin

```bash
make setup-admin
# non-interactive:
go run ./cmd/setup -username admin -password 'a-strong-password' -email admin@example.com
```

Admins are stored in `admin_accounts` — a separate table with its own bcrypt cost-12
hashes, its own sessions and its own 2FA. They are **not** application users: an admin
cannot call `/profile`, and an application user cannot log into the GUI.

## Signing in

1. Open `/gui/login`.
2. Optionally use a passkey, a magic link, or 2FA (TOTP/email) configured in *My Account*.
3. Admins with an explicit link to an enabled organisation IdP can use **Sign in with
   Organization SSO**; local 2FA is still required when enabled. See
   [Admin GUI SSO](37-admin-gui-sso.md).
4. Sessions expire after `ADMIN_SESSION_EXPIRATION_HOURS` (default 8).

The GUI protects state-changing requests with a CSRF token and rate-limits login attempts
per IP. Sensitive mutations (organisation-admin roles, SSO providers/domains/keys and admin
SSO links) also require a recent local step-up re-authentication. See
[Admin step-up authentication](39-admin-step-up.md).

## What each page does

| Page | Use it for |
|---|---|
| **Dashboard** | Counts (users, tenants, applications), recent activity — scoped to the active organization |
| **Organizations** | Create, edit and delete organisations, the top-level tenancy boundary (v2.0). Super-admin only. Each tenant belongs to one organization; an organization can only be deleted once it owns no tenants. |
| **Org Admins** | Manage the active organization's admin memberships (owner/admin). Organization owners and super-admins can create org admins, add existing admins, change roles and remove memberships; the last owner cannot be demoted or removed. |
| **Teams** | Organisation-level groups of end users. Manage members and grant application roles that members inherit; teams are the target of SCIM Groups. |
| **SCIM Provisioning** | Create, rotate and revoke the organisation-scoped SCIM 2.0 bearer tokens used by identity providers. Only organisation owners and super-admins can manage tokens; the plaintext token is shown once and only a hash is stored. |
| **Tenants** | Create tenants under an organization and see their owning organization and application count. |
| **Applications** | Create/edit applications in six tabs: General, Authentication (2FA, passkeys, magic link, SMS, password policy), Security (lockout, delay, CAPTCHA, rate limits), Email (action-link paths, provider bounce webhooks, DSN/ARF mailbox), Branding and Advanced (OIDC provider, audit retention, token TTLs); OAuth providers, frontend URLs |
| **Users** | Search, inspect, deactivate, unlock, revoke sessions, delete; import/export CSV. The list, detail, import/export, trusted devices, social links, passkeys and user sessions are scoped to the active organization. |
| **Roles / Permissions / User Roles** | RBAC per application. Roles and user-role assignments (and their app selectors/user search) are scoped to the active organization's applications; the permissions registry is deployment-global. |
| **Email Servers** | SMTP configurations (global or per app), test sends, the sender-domain check (SPF/DKIM/DMARC) and the per-app [suppression list](21-email.md). Scoped to the active organization (global configs remain super-admin). |
| **Email Types / Templates** | The template registry, the editor with variable hints and live preview. Templates are scoped to the active organization (global defaults remain super-admin); email types stay deployment-global. |
| **OAuth Config** | Social login provider credentials per application (Google, GitHub, …). Scoped to the active organization's applications. |
| **Webhooks** | Endpoints, events, and a filterable delivery log (status, event, body search, date range) with manual redelivery and dead-letter marking. Scoped to the active organization. |
| **OIDC Clients** | Clients for the built-in OIDC provider; secret rotation; metadata export/import; signing-key rotation. Scoped to the active organization. |
| **Session Groups** | Cross-app SSO groups and their member applications. Scoped to the active organization's tenants and applications. |
| **Sessions** | All active sessions per app; revoke one or all for a user. Scoped to the active organization's applications. |
| **API Keys** | Admin and per-app keys, scopes, expiry, usage. App keys and org-bound admin keys are scoped to the active organization; global admin keys are visible/manageable by super-admins only. Org admins can create admin keys bound to their active organization but not global keys. |
| **IP Rules** | Allow/deny rules evaluated before authentication. Scoped to the active organization's applications. |
| **Logs** | Activity log with filters, CSV/JSON export and the audit-retention preset. Logs are scoped to the active organization; the retention preset stays global. |
| **Settings** | DB-backed settings (CORS, 2FA defaults, brute force, trusted-device cookie) with their source (env / DB / default) |
| **AI Provider** | Super-admin-only provider settings (enabled toggle, provider, base URL, model, write-only encrypted API key, Azure API version, token/temperature/timeout, Test connection). Env overrides are shown as badges; the page displays the data-egress notice and key source. See [AI assistant](27-admin-assistant.md). |
| **AI Assistant** | Global bottom-right **AI** launcher on every authenticated page opens a chat panel (720px default, resizable left edge, Maximize/Restore, Minimize/Close): streaming replies, Stop, New chat, Delete, History (latest 20 conversations, load and continue), unavailable/limit notice, tool-call cards, confirmed write-action cards (Confirm/Cancel; destructive tools require typing `DELETE`) and a usage summary. Conversations are private to the signed-in admin and active organisation; chat content is excluded from `ADMIN_ACTION` audit, while confirmed writes write exactly one `ai:<tool>` entry. The system prompt follows the latest user message's language/script. See [AI assistant](27-admin-assistant.md). |
| **Monitoring** | Health of PostgreSQL, Redis and SMTP, plus Prometheus metrics |
| **My Account** | The admin's own password, email, 2FA, passkeys, magic link, backup email, trusted devices and explicit organisation SSO links |

![Email templates: global defaults with engine, scope and active state](../assets/screens/email-templates-1440.webp)

### Organizations (v2.0 foundation)

Organizations sit above tenants: a tenant belongs to exactly one organization and a tenant
cannot be moved between organizations. The migration creates one organization per existing
tenant (the default tenant keeps the well-known default organization id) and every admin
account becomes a super-admin; the **Organizations** page and the admin API
`/admin/organizations` (both super-admin only) list, create, update and delete
organizations. A tenant created
without an explicit organization in the admin API (`organization_id`) uses the default
organization. An organization can only be deleted when it owns no tenants.

The sidebar has an **Organization** switcher on every authenticated admin page. The
selected organization is remembered in the `gui_active_org` cookie (a stale or unknown
value falls back to the default organization for super-admins and to one of the admin's
memberships for org admins), the pages, filters and forms are scoped by it, and a tenant,
application or user of another organization answers 404 even when its URL is opened
directly. New tenants and applications are created in the active organization. The
switcher also shows the caller's role (Super-admin, Owner or Admin) and, for super-admins,
a **Manage** link to the Organizations page. Tenant and application selectors remain
page-local filters: they describe resources inside the active organization and are not
global context. The organization action on the Organizations page switches the active
organization and opens its tenants.

The Users page scopes the list and app filter to the active organization's applications,
and its detail view, activate/deactivate, unlock, import, export, trusted-device, social
account, passkey and user-session actions reject users from another organization. Import
targets must be applications of the active organization.

Each user detail view also shows an **Application Access** panel: direct application
memberships (admin-granted, invitation-confirmed or registration-created) can be
added/removed, and access inherited through team role grants is listed read-only. The admin
API exposes the same via `GET/POST /admin/users/{id}/memberships` and
`DELETE /admin/users/{id}/memberships/{app_id}`, scoped to the user's/active organisation.
Removing a direct membership does not remove team-derived access; access is revoked only if
no direct or team access remains (access tokens and sessions for that app are rejected,
and RBAC caches/sessions are invalidated). Users are now organisation identities; the
Users list for an application is the union of direct members and team-derived members, and
an existing organisation email imported into another application receives a membership
instead of a second identity.

The Dashboard counts, recent activity, API Keys page (app keys, org-bound admin keys and
app selectors) and the Sessions page (list, filters, detail and revoke actions) are scoped
to the active organization as well; global admin API keys stay visible/manageable only as
super-admin keys. A key, session or app from another organization answers 404. Org admins
can create admin API keys bound to their active organization; only super-admins can create
a global (super-admin) key. Org-bound keys are never visible to another organization.

Roles, User Roles and Session Groups are scoped too: the roles/user-roles app selectors
and user search use the active organization's applications, foreign roles, role
assignments, users, session groups or apps answer 404, and session-group tenants/apps are
limited to the active organization. The Permissions registry is deployment-global and
stays visible; creating permissions is super-admin only. Org admins can still use the
permission list in the role editor.

Email server configs, email templates, suppressions, IP rules and activity logs are scoped
to the active organization: app selectors list only its applications, per-app resources of
another organization answer 404, and list endpoints include only its rows (global email
configs/templates stay visible as super-admin defaults). Email types and the audit-retention
preset remain deployment-global.

Webhooks, OAuth provider configs and OIDC clients are scoped too: endpoint/client/config
CRUD, delivery logs, redelivery, secret rotation, metadata export/import and signing-key
rotation use the active organization's applications and answer 404 for another
organization's resources. These pages are scoped to the active organization selected in the
sidebar.

The admin API applies the same scope when the optional `X-Organization-ID` header is sent:
`GET/POST /admin/tenants`, `POST /admin/apps`, `GET /admin/apps/{id}`,
`GET /admin/users/export`, `POST /admin/users/import`, the trusted-device endpoints,
`/admin/rbac/*` roles/user-roles endpoints, the email server/template/suppression endpoints,
the app-scoped send-email/email-config/email-test endpoints, the IP-rule endpoints,
`/admin/activity-logs`, `/admin/webhooks*`, `/admin/webhooks/apps/{app_id}` (including
deliveries), the `/admin/oidc/apps/{id}/*` client endpoints,
`POST /admin/apps/{id}/oauth-config` and `/admin/teams*` (the permissions registry, email
types and email variables stay global) honour it, a tenant created under the header inherits that
organization, an `organization_id` in the request body that conflicts with the header is
rejected, and a cross-organization app, tenant, user, role, config, template, suppression,
rule, log, webhook or OIDC client answers 404/400. `ADMIN_ACTION` audit entries carry
`organization_id` when the request has an active organization.

**Organization-scoped admin keys.** DB admin keys can be bound to one organization. Such
a key implicitly targets its organization (no `X-Organization-ID` needed), rejects a
conflicting header with 400, and is not a super-admin key: it can use the org-scoped
endpoints above but gets 403 on super-admin-only operations (organization CRUD, admin
membership endpoints, `POST /admin/rbac/permissions`, email-type writes and `/metrics`).
The static `ADMIN_API_KEY`, older DB admin keys without an organization and keys created
as "Global (super-admin)" remain super-admin keys. GUI-created org admins may create keys
bound only to their active organization.

**Admin roles.** All existing admin accounts became super-admins. New org admins are
members of one or more organizations with role `admin` (manage resources inside the org)
or `owner` (also manage the org's admin memberships). In the GUI, super-admins use the
organization selector to see every organization; other admins only see organizations they
are members of, and the selected organization comes from their membership set. System-wide
pages (Organizations, Permissions, Email Types, Settings, Monitoring) are super-admin only;
the **Org Admins** page is limited to super-admins and owners. Org admins can still use
global registries where a scoped page needs them (for example the permission list in the
role editor and email types in the template editor), but cannot create or edit them.

**Teams.** An organisation's teams live on the **Teams** page (`/gui/teams`, allowed for
org admins and owners). Each team has members (users of the organization's applications)
and role grants: choose an application and one of its roles, and every team member
inherits that role and its permissions. Inherited roles are resolved by the RBAC service
together with direct user roles; granting/removing a team role or changing a membership
invalidates the affected users' RBAC caches and their sessions in the affected
applications. Deleting a team removes its memberships and grants. The admin API exposes
`/admin/teams` (list/create), `/admin/teams/{id}` (get/update/delete),
`/admin/teams/{id}/members` (list/add/remove) and `/admin/teams/{id}/roles`
(list/grant/remove), all scoped by the active organization (`X-Organization-ID` or an
org-bound key).

Users are organisation-level identities: the same normalised email in an organisation is a
single identity shared by its applications, and a user needs a direct membership or a team
role grant to access an application. Team role grants apply to the organisation identity
and give its members access to the granted application; the admin user list per application
is the union of direct and team-derived members. Identity foundations (`users.organization_id`,
`user_app_memberships`, `user_aliases`) were added in migration `20261230`; migration
`20261231` merged duplicate identities, removed `users.app_id` ownership and switched
login/token/access enforcement to the organisation identity. The role grants,
cache/session invalidation and SCIM-ready team model are in place.

The admin membership API (`/admin/organizations/{id}/admins`) accepts super-admin/global
keys and organization-bound admin keys acting as the owner-level credential for their own
organization. Organization-bound keys cannot target another organization (404), cannot
create/add super-admins, and remain subject to the last-owner guard; `organizations:read`
allows listing and `organizations:write` allows membership mutations. Adding an existing
member with the same role is idempotent (200) and removing an already-absent membership is
idempotent (204). The same owner-level membership management is available in the GUI, where
it is limited to organization owners and super-admins; issue organization-bound keys only
to trusted owners/automation. Deleting an organization removes its admin memberships and
org-bound admin keys. Organization metadata editing by owners is not enabled yet.

SCIM provisioning is implemented: the **SCIM Provisioning** page (`/gui/scim`, owner and
super-admin only) creates, rotates and revokes organisation-scoped SCIM bearer tokens. The
plaintext token is shown once at creation/rotation and only its SHA-256 hash is stored; the
page lists labels, prefixes, creators, last-used and revocation times. SCIM Users map to
organisation identities (no app membership is invented); SCIM Groups map to teams, and
application access still comes from team role grants/direct memberships. See the
[SCIM guide](26-scim.md) for IdP setup (Okta, Entra ID, Keycloak), supported attributes,
filters, `.search`/`If-Match`, PATCH and limitations. Organisation metadata remains super-admin managed. The full
design is in the
[v2.0 tenancy design](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/design/v2-tenancy.md).

Two pages are reachable from the email area rather than the sidebar:

- **Suppressed addresses** (*Email Servers → Suppressed addresses*) lists every address
  that must not receive mail, with its reason, source and expiry. Add entries manually
  when a provider reports a bounce you have not automated yet.
- **Sender check** (the shield icon on an SMTP row) runs the SPF/DKIM/DMARC lookup for
  that configuration's From domain and shows the records it found.

### Audit retention

The Logs page carries a retention card: choose a global preset (90, 180 or 365 days, or a
custom 1–3650) or leave it on **Severity defaults**. Saving the preset rewrites
`expires_at` for existing logs of applications without an override — rows of applications
that have their own override are left alone. An application can override the preset
(1–3650 days) in its edit form; the override wins over the global preset, and clearing
the field falls back to it. With no preset set, the per-severity defaults from
configuration apply, as before.

Every change is written to the activity log as `RETENTION_UPDATED` with the scope, the
old and the new value, and the admin who made it. The event is classified as critical, so
it is never sampled and never filtered by the anomaly gate that applies to informational
events. Exports are independent of retention and stay capped at 10,000 rows.

### Password policy presets

The application form's **Password Policy** block has a preset selector. Picking
**NIST 800-63B** or **PCI-DSS** fills the eight `pw_*` fields; picking **Custom** stops
touching them, so an existing policy is never overwritten unless someone saves the form.
The fields are persisted as ordinary per-application overrides (no new state), and the
form shows the preset's rationale and a warning when a field no longer matches the
selected standard.

| Field | NIST 800-63B | PCI-DSS |
|---|---|---|
| `pw_min_length` | 8 | 12 |
| `pw_max_length` | 64 | 128 |
| `pw_require_upper` | off | on |
| `pw_require_lower` | off | on |
| `pw_require_digit` | off | on |
| `pw_require_symbol` | off | on |
| `pw_history_count` | 0 | 4 |
| `pw_max_age_days` | 0 | 90 |

NIST 800-63B deliberately has **no composition rules and no periodic expiry** and asks for
a maximum of at least 64 characters; PCI-DSS 4.0 asks for 12 characters with mixed
character types, so its preset turns the four complexity switches on, remembers the last
four passwords and keeps the conservative 90-day expiry. Both presets are code constants
(`internal/passwordpolicy`); a repository test reads this table and fails when it drifts.

An optional **breached-password check** in the same block (off by default) rejects a
password found in the Pwned Passwords corpus at or above a configurable count (default 1).
Only the first five hex characters of the password's SHA-1 are sent to
`api.pwnedpasswords.com` (k-anonymity) and the returned suffix list is compared locally;
responses are cached in-process for 15 minutes. If the API is unreachable the password is
allowed and the failure is logged, so an outage does not block registration or password
reset. The NIST 800-63B preset assumes this check is enabled.

### Admin action audit

Every successful **mutating** request on an admin surface — the GUI and the admin API —
writes one `ADMIN_ACTION` entry to the activity log (filter the Logs page by that event
type). This covers applications, tenants, users (toggle, unlock, import, trusted devices),
OAuth providers, IP rules, API keys, OIDC clients (create, update, delete, rotate secret,
import, signing-key rotation), DB-backed settings (update and reset), email servers and
the suppression list, email templates/types, RBAC roles, webhooks and the audit-retention
preset. Read requests and failed requests (4xx/5xx) are not recorded, and a short skip list
keeps previews, test sends and IP checks out.

Each entry carries `admin` (the GUI username, or `admin-api` for an admin API key
request), `action` (HTTP method plus the matched route template, e.g.
`PUT /gui/applications/:id`), `target` (the concrete path), `app_id` (the application the
route is scoped to, otherwise the default application), `via` (`gui`/`api`), `method`,
`route` and `status`. Request bodies are never stored, so passwords, API keys, SMTP
passwords and client secrets cannot appear in the audit trail. The event is classified as
important so the informational anomaly gate cannot drop it.

Reads, ordinary local logins and API-key authentication itself are covered by their own
events (`LOGIN`, activity logs, `[webhook]` lines) rather than `ADMIN_ACTION`. Admin GUI SSO
callbacks are the exception: `admin_sso.login`, `admin_sso.login_failed`,
`admin_sso.link` and `admin_sso.link_failed` are recorded as `ADMIN_ACTION` entries with
`surface=admin-sso` because they authenticate or link an admin account. Step-up events use
`admin_step_up.required`, `admin_step_up.unavailable`, `admin_step_up.success` and
`admin_step_up.failed`; see [Admin step-up authentication](39-admin-step-up.md).

### OIDC client metadata and signing-key rotation

The **OIDC Clients** page carries a card with three operations scoped to one application:

- **Export JSON** downloads the client metadata bundle (`format`
  `auth-api.oidc-clients`, version 1): client id, name, description, redirect URIs,
  allowed grants and scopes, consent/PKCE/active flags and presentation fields. Secrets are
  never part of an export — the database stores only a bcrypt hash, and the plaintext is
  shown once at creation.
- **Import** creates the clients of a pasted bundle. The whole bundle is validated first
  (format, version, redirect URI schemes, grants and scopes); a malformed bundle is
  rejected with nothing written. A client whose `client_id` is already in use — in this or
  another application, or twice in the bundle — is reported as a conflict and **not
  overwritten**. Each created confidential client gets a fresh secret, shown once in the
  result; public clients get none. **Dry run** validates and reports without writing.
  The same operations are on the admin API: `GET /admin/oidc/apps/{id}/clients/export`
  and `POST /admin/oidc/apps/{id}/clients/import?dry_run=true`.
- **Rotate key** generates a new RSA signing key for the provider of that application. The
  new key signs immediately; the previous key stays in the JWKS under its old `kid` until
  `previous_key_retire_at` (one ID-token lifetime), then disappears. No restart is
  needed. The same action is `POST /admin/oidc/apps/{id}/signing-key/rotate`; the full
  procedure is in the [runbook](26-runbook.md).

On the webhook side, *Webhooks → Deliveries* is the operation console: filter by status
(`success`, `pending`, `failed`, `dead_letter`), search the response body, and replay one
attempt or every permanently failed event of an endpoint.

## Application settings worth knowing

The application form is split into six tabs: **General** (identity and frontend URL),
**Authentication** (2FA, passkeys, magic link, SMS, password policy), **Security** (lockout,
progressive delay, CAPTCHA, rate limits), **Email** (action-link paths, provider bounce
webhooks, DSN/ARF mailbox), **Branding**, and **Advanced** (OIDC provider, audit retention,
token TTLs). Rarely used blocks collapse by default and show a configured/not-configured
badge; the active tab is remembered per application, and field names/save behaviour are
unchanged.

- **Branding** — logo URL, display name, primary/secondary colour and theme. Exposed
  publicly via `GET /app-config/:app_id` and applied to the hosted OIDC pages. Organisation
  SSO login surfaces use separate organisation-scoped branding; see
  [SSO login branding](38-sso-login-branding.md).
- **Password policy** — minimum/maximum length, character classes, history count, maximum
  age. Enforced on registration, reset and change.
- **2FA policy** — master switch, required-for-all, allowed methods (TOTP, email, SMS,
  passkey), trusted devices and their maximum lifetime.
- **Token TTLs** — per-app access/refresh lifetimes; `0` inherits the environment.
- **Brute force** — lockout thresholds and durations, progressive delay, CAPTCHA; each can
  be overridden per application or left to the global default.

Everything here is a **database override**: an environment variable with the same name
wins. *Settings → Info* shows the effective value and where it came from.

## Settings precedence in the GUI

```
env  >  database (GUI)  >  default
```

If a change in the GUI has no effect, the value is set in the environment. This is by
design — operators must be able to pin critical values outside the database.

## API key scopes

DB-backed admin and app API keys enforce their `scopes` on every `/admin/*` and
`/app/:id/*` route (`resource:read` for GET/HEAD, `resource:write` for mutations).
An **empty scope list denies all API access**; use `*` for unrestricted access,
`resource:*` for all actions on one resource, or the broad `admin:read`/`admin:write`
(admin keys) and `app:read`/`app:write` (app keys) scopes. The static `ADMIN_API_KEY`
environment key remains unrestricted by design.

| Key type | Scope resources |
|---|---|
| Admin | `logs`, `organizations`, `teams`, `scim`, `tenants`, `apps`, `email`, `rbac`, `webhooks`, `users`, `ip-rules`, `oauth`, `oidc`, `metrics` |
| App | `email`, `webhooks` |

Examples: `users:read`, `tenants:write`, `apps:read,email:write`, `rbac:*`, `*`.
App-scoped admin sub-routes are least-privilege: `/admin/apps/{id}/ip-rules` needs
`ip-rules:*`, `/admin/apps/{id}/email-*` needs `email:*`, `/admin/apps/{id}/oauth-config`
needs `oauth:*` (otherwise `apps:*`). A route added without a scope resource mapping is
denied for DB keys and fails the route-inventory test in CI.

## Security notes

- The GUI session cookie is `HttpOnly`; never expose `/gui` on a domain you do not
  control.
- `/admin/*` JSON routes use `X-Admin-API-Key`, **not** the GUI session. Rotate
  `ADMIN_API_KEY` like any other secret.
- The GUI does not implement per-admin roles: every admin account is a superuser. Create
  one account per person, give each its own password and 2FA, and remove leavers.

