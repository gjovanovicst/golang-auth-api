# Enterprise SSO admin GUI, IdP setup and support runbook

This guide covers the owner-facing **Enterprise SSO** page, organisation-scoped DNS domain
verification, OIDC/SAML provider administration, SSO policy and the IdP-specific setup for
Microsoft Entra ID, Okta and Keycloak. For incident response, certificate/key rotation,
outage and rollback procedures, see the
[Federation operations runbook](32-federation-operations-runbook.md).

The GUI is available at **Security → Enterprise SSO** (`/gui/enterprise-sso`). It operates
on the active organization. Only **organization owners and super-admins** can open or mutate
it; organization admins use the scoped admin API and receive `403` on the GUI page.

## GUI workflow

1. Switch to the target organization with the sidebar organization switcher.
2. **Verified email domains** — claim a domain, publish the DNS TXT record shown
   (`_authapi-verify.<domain>`), then click Verify. Domains are globally unique; an enabled
   provider using a verified domain must be disabled before the domain can be deleted.
3. **Identity providers** — add OIDC or SAML. The provider form shows the exact OIDC redirect
   URI, SAML SP metadata URL and SAML ACS URL to register at the IdP. Use **Test** to run
   OIDC discovery/JWKS checks or SAML metadata/certificate validation. **Edit** keeps the
   client secret / stored IdP metadata when the secret or metadata field is left empty;
   secrets and metadata are never displayed back. The **Enabled** checkbox is explicit.
4. **SSO login branding** — optionally set a display name, public HTTPS logo URL and
   primary/secondary hex colours for SSO login surfaces, with organisation-name and
   deployment-theme fallbacks. See [SSO login branding](38-sso-login-branding.md).
5. **SSO policy** — set the organization default and optional per-application overrides to
   `optional` or `required`. The GUI refuses `required` until at least one domain is verified
   and one provider is enabled. Delete a row to fall back to the less-specific policy.

All GUI mutations are CSRF-protected and recorded as `ADMIN_ACTION` activity entries. In
v2.6 the admin GUI can also sign in through an organisation IdP for explicitly linked
admins; see [Admin GUI SSO](37-admin-gui-sso.md). Local admin password + 2FA/passkey login
remains the break-glass path if an IdP or policy locks out app users. App users on a verified
domain with an enabled matching provider are blocked from `POST /login` under `required` and
see `sso_required` in public app config and provider discovery.

## Microsoft Entra ID

### OIDC

1. App registrations → create a registration; add a **Web** redirect URI equal to the
   `oidc_redirect_uri` shown by the provider form
   (`<PUBLIC_URL>/auth/sso/oidc/callback`).
2. Certificates & secrets → new client secret. Enter it only in the provider form (write-only).
3. Token configuration → add optional claims for the **ID token**:
   - `email` (the standard email claim), and
   - `verified_primary_email`.
   Our OIDC verification accepts either standard `email_verified=true` or Entra's
   `verified_primary_email` claim (the value must be the selected email when it is a string).
   Entra does not emit `email_verified`, so the optional claim is required.
4. Use issuer `https://login.microsoftonline.com/<tenant-id>/v2.0` and scopes
   `openid profile email`. The discovery URL can be left empty; the issuer's
   `/.well-known/openid-configuration` is used. Set the email claim to `email`.
5. Add the DNS-verified email domain to the provider's allowed domains, test discovery/JWKS,
   enable the provider, then set the policy to `required` when ready.

### SAML

1. Enterprise applications → New application → create a SAML toolkit/custom SAML app.
2. Basic SAML Configuration:
   - **Identifier (Entity ID)** = the provider's `saml_metadata_url` (SP entity ID),
   - **Reply URL (Assertion Consumer Service URL)** = `saml_acs_url`.
3. User attributes & claims: NameID format email, email claim mapped to the user's email;
   the API accepts `email`, `mail`, WS-Federation email, `urn:oid:0.9.2342.19200300.100.1.3`
   or an email-format NameID.
4. Download the Federation Metadata XML and paste it into **IdP metadata XML**. Start with the
   provider disabled; test metadata parsing, enable it and register the SP metadata URL/ACS
   with the IdP as needed.

## Okta

### OIDC

1. Applications → Create App Integration → OIDC → Web Application.
2. Sign-in redirect URI = the provider `oidc_redirect_uri`; assign the app to users/groups.
3. Copy client ID/secret (secret write-only in our form). Use the org authorization server
   issuer `https://<org>.okta.com/oauth2/default` (or your custom authorization server issuer)
   and discovery; scopes `openid profile email`. Okta can emit `email_verified` for the email
   scope; if you use a custom authorization server, configure the claim mapping there.
4. Verify the domain, add it to the provider allowed domains, test and enable.

### SAML

1. Applications → Create App Integration → SAML 2.0.
2. Single Sign-On URL = `saml_acs_url`; Audience URI (SP Entity ID) = `saml_metadata_url`.
3. NameID format EmailAddress, nameID value = user's email; add `email` attribute.
4. Copy the IdP metadata (or metadata URL XML) into the provider form, validate and enable.

## Keycloak

### OIDC

1. Clients → Create client → OpenID Connect, confidential access type.
2. Valid redirect URI = the provider `oidc_redirect_uri`; copy client secret.
3. Use issuer `https://<host>/realms/<realm>` and discovery (default
   `.../realms/<realm>/.well-known/openid-configuration`), scopes `openid profile email`.
4. Add the email/email_verified client scopes or mappers to the ID token; ensure the user's
   email is verified in Keycloak.

### SAML

1. Clients → Create client → SAML; client ID = SP entity ID (`saml_metadata_url`); valid
   ACS URL = `saml_acs_url`.
2. Set NameID format email, map the user's email into an `email` attribute (or use an
   email-format NameID).
3. Download the realm/client SAML metadata XML and paste it into **IdP metadata XML**.
   Keycloak metadata can be served from the realm's SAML descriptor URL; import the XML once
   while the provider is disabled, then test and enable.

## Support runbook

### IdP outage or user lockout

1. Sign in to the admin GUI using the local admin path (password + 2FA/passkey). This path
   is never redirected through the organisation SSO policy or admin SSO linking.
2. Go to **Security → Enterprise SSO → SSO policy**. Set the org or app policy to `optional`,
   or delete the row. Users can then use local login again.
3. If the provider configuration is broken, disable/delete the provider on the same page. A
   disabled provider makes the `required` policy inactive for the domains it no longer accepts.
4. Re-check the domain and provider after the IdP recovers; re-enable and set `required`.

### Policy is not enforcing

Check, in order: an effective `required` row exists (app override or org default); the user's
email domain is **verified**; the domain is DNS-verified for the correct organization; an
**enabled** provider exists and its `allowed_email_domains` includes the domain (empty means
any verified org domain). Check `GET /admin/organizations/{id}/sso-policies` and
`GET /auth/sso/{app_id}/providers` (`sso_required`) for the public view. `required` cannot be
saved until a verified domain and enabled provider exist.

### OIDC troubleshooting

- **Discovery/JWKS fail**: use **Test**; confirm issuer/discovery URL, egress HTTPS to the IdP,
  and that the discovery document's issuer exactly matches the configured issuer. Test again
  after certificate/secret rotation.
- **Email rejected**: OIDC requires a verified email claim and a verified organization domain.
  Configure `email_verified=true` (Keycloak/Okta) or Entra's `verified_primary_email` optional
  ID-token claim; confirm the configured email claim name and the allowed-domain list.
- **Redirect URI mismatch**: register the exact `oidc_redirect_uri` shown on the provider
  form, and keep `PUBLIC_URL` externally correct.
- **Secret rotation**: use Edit and paste the new secret; leaving it empty keeps the stored
  ciphertext. Secrets are encrypted with the versioned webhook keyring.

### SAML troubleshooting

- **Signature/metadata errors**: re-import fresh IdP metadata; check certificate expiry and
  rotation; the SP accepts responses signed by metadata certificates only. Encrypted
  assertions are not supported (no SP decryption key); SP-signed AuthnRequests and SLO/
  IdP-initiated login are not advertised. Set clock skew tolerance only within normal IdP
  drift (2 minutes).
- **InResponseTo/replay errors**: users must begin at the app login page (SP-initiated);
  IdP-initiated responses are refused. The browser state cookie and single-use RelayState
  must survive the round trip; assertion IDs are cached in Redis for replay protection.
- **ACS/Destination errors**: the IdP must post to the exact `saml_acs_url` with the exact
  `saml_metadata_url` entity/audience; update the IdP after editing a provider.

### Rollback and audit

- All provider/domain/policy changes are audited under **Activity Logs → ADMIN_ACTION**, and
  the provider/policy tests are visible in the GUI.
- To roll back the feature, deploy the previous binary; the additive
  `organization_sso_policies`, `organization_domains`, `organization_sso_providers` and
  `user_external_identities` tables are safe to leave. Dropping them requires the `20261238`
  rollback guidance in [migrations](22-migrations.md). Keep at least one owner/super-admin with
  admin GUI access before changing SSO policy.
