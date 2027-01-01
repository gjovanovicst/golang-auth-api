# Admin GUI SSO

**Status:** v2.6. Admin GUI sign-in through an existing organisation OIDC or SAML provider is
implemented. This is separate from application-user SSO: an admin SSO login authenticates an
**existing** admin account and never creates or links one by email.

## Prerequisites

- An organisation with at least one **DNS-verified** domain.
- An enabled organisation OIDC or SAML provider for that organisation, configured through
  [Enterprise SSO](28-enterprise-sso.md) / [SAML 2.0](29-enterprise-sso-saml.md).
- An existing admin account that is a member of the provider's organisation (or a
  super-admin).
- An explicit link between that admin and the provider's immutable IdP subject.

The provider's existing callback URLs are reused, so no second IdP registration is needed:

- OIDC: `<PUBLIC_URL>/auth/sso/oidc/callback`
- SAML ACS: `<PUBLIC_URL>/auth/sso/saml/<provider_id>/acs`

Apply migration `20261242` before enabling the feature. It adds only
`admin_external_identities`; existing admins, organisation providers and application-user
federation are unchanged.

## Sign-in flow

1. Open `/gui/login` and choose **Sign in with Organization SSO**.
2. Enter the admin's email address. The page discovers providers only for the organisation
   that owns the **verified** email domain. Unknown or unverified domains receive a generic
   "no providers" response, and providers from other organisations are never enumerated.
   The discovery page then displays the organisation's validated SSO branding (display
   name, logo and colours) with a safe fallback to the organisation name and deployment
   theme; see [SSO login branding](38-sso-login-branding.md).
3. Choose an enabled provider. The API creates a single-use, browser-bound transaction in
   the shared state store and redirects to the IdP with OIDC state/nonce/PKCE or SAML
   RelayState/AuthnRequest.
4. On the provider callback the API verifies the IdP response, then resolves the immutable
   provider subject to an enabled `admin_external_identities` row. The admin account,
   provider and link must still be enabled, and the admin must still have organisation
   membership (or be a super-admin).
5. If the admin has local 2FA enabled, the existing temporary 2FA session and
   `/gui/2fa-verify` flow are used. After local 2FA, the normal admin session cookie is
   created. If 2FA is not enabled, the admin session is created directly.
6. The resulting session uses the existing admin cookie and organisation-scope middleware.
   Organisation membership, super-admin/owner guards and application permissions are still
   checked on every subsequent request.

OIDC ID-token validation uses the provider's discovery/JWKS configuration (signature,
issuer, audience, expiry, nonce and `azp` where applicable). SAML responses use the provider
metadata and the same signature/issuer/audience/destination/`InResponseTo`/replay checks as
application SSO. Admin SSO does not auto-create an admin or membership.

The steps to and from the IdP use a short "Continue" page instead of a redirect, because browsers
block or strip cookies from such redirects. Keep `OAUTH_STATE_COOKIE_SAMESITE` at its default for
SAML: with `lax` or `strict` the browser does not send the login state with the IdP's `POST`. The
default cookie needs HTTPS, except on localhost.

### Routes

| Route | Auth | Purpose |
|---|---|---|
| `GET /gui/sso/login` | Public | Email/domain and provider discovery page |
| `POST /gui/sso/login` | Public, rate-limited | Find enabled providers for a verified domain |
| `POST /gui/sso/login/{provider_id}` | Public, rate-limited | Start admin login at the selected provider |
| `GET /auth/sso/oidc/callback` | Public | Shared OIDC callback (admin state is distinguished from app SSO) |
| `POST /auth/sso/saml/{provider_id}/acs` | Public | Shared SAML ACS (admin RelayState is distinguished from app SSO) |
| `POST /gui/my-account/sso/link` | Admin session | Start an explicit link flow for the current admin |
| `POST /gui/my-account/sso/links/{id}/toggle` | Admin session | Enable/disable one of the current admin's links |
| `POST /gui/my-account/sso/links/{id}/delete` | Admin session | Remove one of the current admin's links |

The public discovery/start routes are IP rate-limited. Generic failures redirect to
`/gui/login?sso_error=1`; link failures redirect to `/gui/my-account?sso_error=1`. Neither
reveals whether an admin account, link, membership or provider exists for the subject.

## Linking and unlinking

Open **My Account → Organization SSO**. The section lists the current admin's links with
their provider, organisation, display email/subject, enabled state and last SSO sign-in.
Each link can be disabled, re-enabled or unlinked.

- **Self-service:** an org admin can link or unlink providers belonging to organisations
  where they have a membership.
- **Super-admin:** a super-admin can link through any provider they administer.
- **Immutable subject:** a link stores the IdP subject returned by the provider. Email is
  display-only; changing the IdP email or the admin email does not rewrite the link, and an
  email match is never used to resolve or create a link.
- **Uniqueness:** `(provider_id, subject)` and `(provider_id, admin_id)` are unique. A second
  link for the same identity or the same admin/provider fails generically.
- **Disabling:** a disabled link (or disabled provider) denies subsequent SSO login
  immediately. It does not remove the local password/2FA/passkey break-glass path.
- **Removal:** deleting a provider cascades its admin links. Removing an admin account also
  removes its links.

Linking starts only from an authenticated admin session and binds the link transaction to
that admin. The callback itself does not create an admin account.

## 2FA and break-glass

Local password, passkey and magic-link sign-in remain available for every admin,
including super-admins and linked admins. A linked admin with TOTP or email 2FA enabled
must complete that local 2FA step after the provider callback; passing the IdP login does not
bypass it. A failed or disabled SSO link never changes the local password or 2FA settings.

## Rollback and key rotation

- **Turn it off:** disable the provider or the admin's link. Local sign-in does not change.
- **Roll back the release:** start the previous image and leave `admin_external_identities` in place.
  `20261242_add_admin_external_identities_rollback.sql` deletes all links; every admin must then link
  again.
- **Rotate the provider's secret, certificate or encryption key:** follow the
  [federation operations runbook](32-federation-operations-runbook.md). Links are not affected while
  the IdP keeps the same subject. If you change the IdP, the SAML NameID format or the OIDC client,
  check whether subjects change; admins must then link again.

## Audit and operations

Admin SSO lifecycle events are written to the activity log as `ADMIN_ACTION` entries with
`surface=admin-sso`, `via=gui` and actions:

- `admin_sso.login` / `admin_sso.login_failed`
- `admin_sso.link` / `admin_sso.link_failed`

Details contain safe identifiers (provider/organisation/link IDs, 2FA flag and a generic
reason) and never contain ID/access tokens, SAML assertions, NameIDs, provider subjects or
the OIDC client secret. Link start, enable/disable and unlink requests are also covered by
the existing GUI mutation audit; provider deletion and other organisation-SSO mutations keep
their existing `ADMIN_ACTION` audit records.

For troubleshooting, confirm in this order:

1. The organisation domain is verified and the provider is enabled.
2. The provider metadata/discovery is healthy (use the Enterprise SSO test action).
3. The admin has a link for the exact immutable subject (not merely the same email).
4. The link is enabled and the admin still has organisation membership (or is a super-admin).
5. The admin's local 2FA state, if enabled, is completed through the normal GUI 2FA page.

Use a different browser or local password sign-in if an SSO callback or IdP session is
stale. Rotating provider keys/certificates and removing the link are the standard recovery
paths; there is no email-based auto-link fallback.
