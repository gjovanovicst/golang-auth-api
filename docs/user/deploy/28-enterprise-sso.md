# Enterprise SSO (OIDC)

**Status:** v2.1 federation work. Upstream **OIDC** login/callback/JIT, admin API and the
owner-facing [Enterprise SSO admin GUI](31-enterprise-sso-admin-gui-idp-setup.md) are
implemented. SAML IdP metadata/config, per-provider SP metadata and the SAML
AuthnRequest/ACS login flow are also implemented — see
[SAML 2.0](29-enterprise-sso-saml.md). Policy enforcement is available; SCIM completion
remains in the v2.1 milestone. The section below describes the available OIDC API flow.

## How it works

1. An organisation claims an email domain and proves ownership with a DNS TXT record.
2. The organisation configures an upstream OIDC provider (issuer/discovery URL, client id,
   write-only client secret, scopes, allowed verified email domains and optional JIT/team).
3. The application login page asks the API which providers are enabled and shows a
   **Sign in with ...** button, including the organisation's safe SSO branding when
   configured. See [SSO login branding](38-sso-login-branding.md).
4. `/auth/sso/{app_id}/{provider_id}/start` redirects to the IdP with state, nonce and PKCE.
5. The callback validates the state, exchanges the code, verifies the ID token and resolves
   or JIT-provisions the organisation identity.
6. The browser is redirected to the allow-listed frontend with a short-lived `sso_code`.
   The frontend exchanges that code at `POST /auth/sso/exchange` for normal Auth API tokens;
   access/refresh tokens never travel in a callback URL.

JIT is **off by default**. When enabled, a first-time IdP identity creates an organisation
user (no password, email verified), a direct membership for the requested application and
the provider's optional default team membership. Role grants on that team are admin-owned;
the IdP cannot assert RBAC roles.

## Configure via the admin API

The admin API is authenticated with an admin key and scoped to the organisation (global key
plus `X-Organization-ID`, or an organisation-bound key). The organisation owner/super-admin
manages provider settings; secrets are never returned.

```bash
BASE=http://localhost:8080
ORG=00000000-0000-0000-0000-000000000001
ADMIN="X-Admin-API-Key: <admin-key>"

# 1. Claim the email domain; keep the returned verification token.
curl -sS -X POST "$BASE/admin/organizations/$ORG/domains" \
  -H "$ADMIN" -H 'Content-Type: application/json' \
  -d '{"domain":"example.com"}'

# 2. Publish DNS TXT:
#    _authapi-verify.example.com  TXT  "authapi-domain-verification=<verification_value>"
# 3. Verify it (replace <domain-id>).
curl -sS -X POST "$BASE/admin/organizations/$ORG/domains/<domain-id>/verify" -H "$ADMIN"

# 4. Create the OIDC provider. The secret is write-only; leave it empty on update to keep it.
curl -sS -X POST "$BASE/admin/organizations/$ORG/sso-providers" \
  -H "$ADMIN" -H 'Content-Type: application/json' -d '{
    "name": "Corp Entra ID",
    "enabled": false,
    "jit_enabled": true,
    "allowed_email_domains": ["example.com"],
    "issuer": "https://login.microsoftonline.com/<tenant>/v2.0",
    "client_id": "<client-id>",
    "client_secret": "<client-secret>",
    "scopes": ["openid","profile","email"]
  }'

# 5. Test discovery/JWKS, then enable the provider through an update.
curl -sS -X POST "$BASE/admin/organizations/$ORG/sso-providers/<provider-id>/test" -H "$ADMIN"
```

The provider response includes `oidc_redirect_uri`; register that exact URL at the IdP:
`https://<PUBLIC_URL host>/auth/sso/oidc/callback`. `PUBLIC_URL` must be the externally
reachable API base. A provider cannot be enabled until its stored secret decrypts and
discovery/JWKS validation passes.

## Application login flow

```text
GET  /auth/sso/{app_id}/providers                  # enabled provider id/name/kind + safe org branding
GET  /auth/sso/{app_id}/{provider_id}/start?redirect_uri=...
GET  /auth/sso/oidc/callback?state=...&code=...    # IdP redirect; API redirects to frontend
     -> <redirect_uri>?sso_code=<short-lived-code>
POST /auth/sso/exchange  {"code":"<sso_code>"}     # returns access_token + refresh_token
```

`redirect_uri` must be in `ALLOWED_REDIRECT_DOMAINS`; if omitted the existing default
frontend redirect is used. The exchange requires the same browser cookie that started the
login and the code is single-use/TTL 60 seconds. The state cookie is HTTP-only and follows
the existing `OAUTH_STATE_COOKIE_SAMESITE` policy (`none` by default for cross-site
frontends, `lax`/`strict` for same-site deployments).

## Security controls

- Login transaction (provider, organisation, OIDC nonce, PKCE verifier) is stored server-side
  in Redis; only a signed state with a single-use nonce is exposed to the browser.
- State is browser-bound; callback and exchange reject mismatched/replayed cookies/codes.
- OIDC ID tokens are verified with the IdP JWKS: signature, issuer, audience, expiry and
  nonce; `azp` is checked when present. Discovery/JWKS/token requests use a bounded HTTP
  client that blocks redirects and allows HTTP only for loopback development.
- The asserted email must be verified and must belong to a DNS-verified organisation domain
  (and the provider's allowed domain list). Standard OIDC `email_verified=true` and Microsoft
  Entra's `verified_primary_email` optional ID-token claim are accepted; configure the
  appropriate claim in the IdP. Linking is by immutable IdP subject, never by email alone,
  and never crosses organisations.
- External identities are linked without changing the local password. SSO delegates MFA to
  the IdP; local TOTP/email/SMS 2FA remains for password login. Organisation admins can also
  sign in through the admin GUI using their organisation IdP in v2.6; local admin GUI login
  remains the break-glass path. See [Admin GUI SSO](37-admin-gui-sso.md).
- A callback error is logged server-side without tokens/assertions/secrets and returns a
  generic 400 to the browser. Successful logins write a `LOGIN` activity entry with
  `method=sso` and the provider name.

## Current limits

- SAML 2.0 login is covered in [SAML 2.0](29-enterprise-sso-saml.md); org/app policy
  enforcement (`optional`/`required`), the admin GUI and SCIM completion remain in the v2.1
  milestone.
- `20261231` rollback remains restore-from-backup + previous binary.
