# Admin step-up authentication

**Status:** v2.6. Sensitive admin GUI actions require a recent local re-authentication. This
is a browser-session protection; admin API keys remain governed by their own scopes and do
not use browser step-up.

## How it works

1. A successful local admin sign-in issues a short-lived **step-up marker** (10 minutes)
   bound to the current admin session and admin account. The marker is stored in Redis:
   - password-only login issues it after password verification;
   - password + 2FA login issues it only after the enabled second factor completes;
   - passkey, magic-link and organisation-SSO sign-ins do **not** issue it; those sessions
     must complete the local password (+ enabled 2FA) step-up flow before sensitive actions.
2. A protected GUI action checks the marker. If it is missing, expired or bound to another
   admin/session, the action is rejected and the browser is sent to `/gui/step-up`; HTMX
   requests receive `HX-Redirect` to the same page. The action is not executed automatically
   after re-authentication: the admin returns to the page and repeats it.
3. The re-authentication page asks for the admin's local password. If the account has TOTP or
   email 2FA enabled, the admin must complete that same second factor (including a recovery
   code when configured) before the marker is issued for the existing session.
4. Logging out deletes the session and its step-up marker. Expired markers are removed by
   Redis TTL. The marker is never issued by an API-key request and an API-key scope cannot
   satisfy or bypass a browser step-up check.

`GET /gui/step-up` and the enabled second-factor page are authenticated GUI routes. Both
forms use the normal CSRF token and rate-limit protections. A Redis failure while checking
or issuing the marker fails closed with a retryable `503`. The same applies to the admin
session itself: during a Redis outage GUI requests return `503` and the session cookie is
kept, so an admin who already stepped up can repeat the action once Redis recovers.

## Protected actions

| Area | Protected GUI mutations |
|---|---|
| Organisation admins | Create, add, role change and remove |
| Enterprise SSO domains | Claim, verify and delete |
| Enterprise SSO providers | Create, update and delete OIDC/SAML providers |
| Application SAML IdP | Config save, signing-key rotation, service-provider save/delete |
| OIDC clients | Create, import, update, delete, rotate client secret, rotate signing key |
| Admin SSO links | Start linking, enable/disable and unlink |
| SCIM targets | Create, update and delete |

SSO policy and SSO login-branding changes are outside this initial step-up matrix; they
remain owner/super-admin guarded and audited as before. Provider connection tests are
read-only diagnostics and do not require step-up. Any future sensitive action should be
added to this matrix and to the middleware group in `cmd/api/main.go`.

## Admin API-key behavior

The `/admin/*` API is unchanged. A request authenticated with an admin API key is
authorised by that key's scopes and organisation binding; it is not blocked by the browser
step-up marker. Conversely, completing a browser step-up does not add scopes to an API key
or allow browser authentication to call API-key routes.

## Configuration and rollback

`ADMIN_STEP_UP_ENABLED` defaults to `true`. It can be set in the environment, `.env`, or the
admin GUI **Settings → Admin Session** category; the standard priority is environment >
database override > default.

To disable enforcement for rollback while investigating an issue, set:

```bash
ADMIN_STEP_UP_ENABLED=false
```

or switch **Require step-up authentication** off in Settings. Re-authentication login and
marker issuance are harmless while enforcement is disabled; existing sessions may continue
to use sensitive actions without a marker. Re-enabling applies immediately to new protected
requests in every instance.

There is no schema migration for this feature. Rollback is the configuration switch plus
the previous application image; no database restore is required.

## Audit events

The activity log records `ADMIN_ACTION` entries with these action values:

| Action | Meaning |
|---|---|
| `admin_step_up.required` | A protected action was denied because the session marker was missing or expired |
| `admin_step_up.unavailable` | Step-up failed closed because the Redis marker store was unavailable |
| `admin_step_up.success` | Local password (and enabled 2FA, when configured) completed and a marker was issued |
| `admin_step_up.failed` | Password, 2FA, pending-transaction or marker issuance failure |

Details contain safe fields such as `stage`, `method`, `two_fa` and `two_fa_method`; they
never contain passwords, TOTP/email codes, recovery codes or Redis marker values. The
generic `POST /gui/step-up` and `POST /gui/step-up/2fa` route-mutation entries are skipped so
the dedicated step-up event is the single audit record for that request.

## Operator checklist

1. Confirm `ADMIN_STEP_UP_ENABLED=true` and that Redis is shared by all API replicas.
2. Verify an admin with no 2FA can re-authenticate with password and then change a protected
   setting.
3. Verify a 2FA-enabled admin is asked for the configured factor (TOTP/email) after the
   password and cannot use a protected action with only the password.
4. Verify an SSO/passkey/magic-link admin session is asked for local step-up before a
   protected mutation.
5. Verify logout removes the session marker and that waiting past the 10-minute lifetime
   forces re-authentication again.
6. If a rollback is needed, set `ADMIN_STEP_UP_ENABLED=false` (or use Settings) on every
   replica, verify protected actions work, then investigate the Redis/password/2FA path.

Tests cover missing/expired markers, successful password-only and password+TOTP re-auth,
2FA-required admins, Redis failure, session/admin binding, logout cleanup, the step-up
middleware and audit events.
