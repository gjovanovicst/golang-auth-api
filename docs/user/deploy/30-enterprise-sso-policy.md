# Enterprise SSO policy and break-glass

**Status:** v2.1 federation work. Organisation/app SSO policy, local-password enforcement,
public login-page flags and the org admin API are implemented. The admin GUI and broader
provider setup guides are delivered in the remaining #135/v2.1 slices.

## Policy model

Each organisation has an optional default policy and optional app-specific overrides:

| Mode | Behaviour |
|---|---|
| `optional` (default when no policy row exists) | Show configured IdP providers on the login page; local password login remains available. |
| `required` | Hide/disable local password login for matching identities and require SSO. |

The effective policy for an app is the app-specific row, otherwise the organisation
default. An app override can relax an org-wide `required` to `optional` or enforce
`required` for one app.

`required` is only active where all of the following hold:

1. The user's email domain is DNS-verified for the organisation.
2. The app belongs to that organisation.
3. An enabled OIDC/SAML provider exists that accepts that domain (its
   `allowed_email_domains` includes the domain, or the provider allows any verified
   organisation domain).
4. An app-specific or org default policy says `required`.

If no enabled provider accepts the domain, the policy is deliberately inactive for that
domain so a misconfigured provider cannot strand users. The app login page gets the
organisation-level effective flag (`sso_required`) from `GET /app-config/{app_id}` and
`GET /auth/sso/{app_id}/providers`; it can hide the password form and show the IdP buttons.

## Admin API

All endpoints require an admin key scoped to the organisation (global key + header, or an
organisation-bound key); policy mutations are audited by the admin mutation middleware.

```bash
BASE=http://localhost:8080
ORG=00000000-0000-0000-0000-000000000001
ADMIN="X-Admin-API-Key: <admin-key>"

# List org default + app overrides
curl -sS "$BASE/admin/organizations/$ORG/sso-policies" -H "$ADMIN"

# Org-wide required policy
curl -sS -X PUT "$BASE/admin/organizations/$ORG/sso-policies" \
  -H "$ADMIN" -H 'Content-Type: application/json' \
  -d '{"mode":"required"}'

# App-specific override (optional or required)
curl -sS -X PUT "$BASE/admin/organizations/$ORG/sso-policies" \
  -H "$ADMIN" -H 'Content-Type: application/json' \
  -d '{"app_id":"<app-id>","mode":"optional"}'

# Delete an override/org policy by policy id
curl -sS -X DELETE "$BASE/admin/organizations/$ORG/sso-policies/<policy-id>" -H "$ADMIN"
```

`PUT …/sso-policies` refuses `required` until the organisation has at least one verified
domain and one enabled SSO provider. Setting a policy for an app outside the organisation
returns 400. Cross-organisation policy IDs return 404.

## Enforcement

The API password login (`POST /login`) checks the policy before password verification and
returns `403` with a generic `sso_required` failure for a matching verified-domain email.
The admin GUI login stays local (password + 2FA) as the documented break-glass path; a
super-admin/org owner can sign in to the admin GUI and disable/delete the policy or disable
the provider if the IdP is unavailable. Provider and policy changes are audited.

This slice enforces the policy on the local **password** endpoint. Passwordless local
methods (magic link/passkey) and built-in social providers are not intercepted by this
check; use the IdP for those identities or keep their paths disabled by app configuration
until the dedicated policy follow-up. See [OIDC](28-enterprise-sso.md) and
[SAML](29-enterprise-sso-saml.md) for provider setup.

## Domain ownership and conflicts

Domains are globally unique claims. Claim a domain, publish the returned TXT record at
`_authapi-verify.<domain>` with value `authapi-domain-verification=<token>`, then verify it.
An organisation cannot claim a domain already claimed elsewhere, even if that claim is not
verified; only verified domains count for SSO matching, allowed provider domains and policy.
Deleting a verified domain is refused while an enabled provider still uses it.

## Support/rollback

- To break glass, use the admin GUI local login (do not disable it), then set the policy to
  `optional` or delete it via the admin API/GUI.
- To roll back this slice, remove/deploy the previous binary; the additive
  `organization_sso_policies` table can remain. Dropping it requires the `20261238` rollback
  guidance in [migrations](22-migrations.md).
- If users report a lockout, verify the domain is verified, an enabled provider accepts their
  domain, and that the policy is actually `required`; `GET …/sso-policies` and
  `/auth/sso/{app_id}/providers` show the effective state.
