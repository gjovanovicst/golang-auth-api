# Federation operations runbook

This is the operator runbook for v2.1 enterprise federation: OIDC and SAML IdP setup and
rotation, DNS domain verification, key/certificate rotation, SSO outage, break-glass,
incident handling and rollback. Setup screenshots and provider-specific Entra/Okta/Keycloak
steps are in [Enterprise SSO admin GUI and IdP setup](31-enterprise-sso-admin-gui-idp-setup.md).

## Ownership and safe access

- Organisation owners and super-admins manage SSO through **Security → Enterprise SSO**
  (`/gui/enterprise-sso`). The admin API allows super-admin/global keys and
  organisation-bound admin keys for their own organisation (`organizations:read`/`write`).
- An organisation-bound admin key is the owner-level API credential for that organisation:
  issue it only to trusted owners or automation. Org admins can still use the normal admin
  GUI but do not get membership-management permission on the GUI's Admin page.
- Keep at least one working super-admin or org owner with local admin GUI access
  (password + 2FA/passkey). Admin GUI organisation SSO in v2.6 is explicit opt-in for linked
  admins and is not driven by the app SSO policy; local admin login remains the break-glass
  path and must not be disabled during an IdP migration. See
  [Admin GUI SSO](37-admin-gui-sso.md).
- Provider/policy/domain changes are audited as `ADMIN_ACTION`; SCIM provisioning writes
  its own SCIM actor/source audit details. Review Activity Logs after every rotation or
  incident.

## Domain verification and ownership

1. In **Enterprise SSO → Verified email domains**, claim the domain.
2. Publish `_authapi-verify.<domain>` as a TXT record with the displayed
   `authapi-domain-verification=<token>` value. DNS propagation can lag; click Verify again
   after the record is visible from public resolvers.
3. A domain already claimed by another organisation is a conflict (`409`). Claims are
   globally unique even before verification; ask the previous owner to delete their claim
   or remove the domain from the provider first. Do not use wildcards, URLs, ports or IPs.
4. To move a domain between organisations: disable/delete providers using it in the old
   organisation, delete the domain, verify it in the new organisation, then re-verify and
   re-enable providers. Only verified domains are used for SSO matching, provider allowed
   lists and policy.
5. A verified domain cannot be deleted while an enabled provider still uses it. Disable or
   edit that provider first.

## OIDC provider setup and rotation

1. Create the provider (disabled) with issuer/discovery URL, client ID, write-only client
   secret, scopes and allowed verified domains. Register the exact `oidc_redirect_uri`
   shown at the IdP.
2. Run **Test** (discovery + JWKS). Enable only after the test passes and an owner has
   proven the domain.
3. **Client secret rotation:** create a new secret at the IdP while the old secret is still
   valid; edit the provider, paste the new secret, save and Test; then revoke the old secret
   at the IdP. Leaving the secret field empty on a later edit keeps the stored ciphertext.
4. **Encryption keyring rotation:** OIDC client secrets and the signing keys of application
   [SAML IdPs](36-saml-idp.md) use the versioned webhook keyring
   (`WEBHOOK_SECRET_ENCRYPTION_KEY`, `..._KEY_VERSION`, `..._KEY_PREVIOUS`,
   `..._PREVIOUS_VERSION`). Run the API with both current and previous keys, then re-encrypt
   them under the new version. The command reads the same environment as
   the API; dry-run first:
   ```bash
   go run ./cmd/reencrypt-sso -dry-run
   go run ./cmd/reencrypt-sso
   # or: make reencrypt-sso
   ```
   Verify the migrated counts, test each OIDC provider and one login per SAML IdP application,
   and only then remove the previous key. The command is idempotent and refuses key versions it cannot decrypt.
   Removing the previous key before re-encrypting makes old provider secrets and signing keys
   unreadable. Keep
   the keyring out of source control and back it up with the database.
5. **Discovery/JWKS outage:** check egress HTTPS, issuer exact-match, DNS/TLS and the
   IdP's signing-key rollover. The provider Test reports the current failure without
   exchanging a token. The callback fails closed without leaking tokens or assertions.
6. **Issuer/client-ID change:** update the provider only after the IdP has the new client
   registered; re-test and verify a full login with an existing linked user. Disable the
   provider if the old and new client secrets overlap is not supported by the IdP.

## SAML provider setup and certificate/metadata rotation

1. Paste the IdP metadata XML into the SAML provider (disabled). The API validates the
   entityID, SSO/SLO endpoint, signing certificates and metadata size/doctype.
2. Register the provider's `saml_metadata_url` (SP entity ID) and `saml_acs_url` at the
   IdP. Configure NameID/email using the supported attributes listed in
   [SAML 2.0](29-enterprise-sso-saml.md). Keep IdP-initiated login disabled/unsupported.
3. **IdP signing-certificate rollover:** import metadata containing both the old and new
   signing certificates first, then Test; switch the IdP to the new certificate; verify a
   login; finally import metadata with only the new certificate and remove the old one.
   Metadata signing certificates are the trust anchors; XML signatures/issuer/destination/
   inResponseTo/conditions are validated on every login.
4. **SP metadata / ACS changes:** if `PUBLIC_URL` changes, update the IdP with the new SP
   metadata/ACS URLs before disabling the old endpoint. The API does not support encrypted
   assertions or SP-signed AuthnRequests; do not configure the IdP to require them.
5. **SAML outage/clock issues:** verify IdP availability and UTC clock drift (the SP allows a
   bounded skew), re-check the exact ACS/entityID, and re-import current metadata. A
   provider that is disabled or whose metadata cannot be parsed rejects callbacks. State and
   assertion replay are single-use; restarting a login from the app is expected.
6. **Domain change:** add the new verified domain to the provider, verify a login, then
   remove the old allowed domain and eventually the old domain claim.

## SSO outage and break-glass

1. Sign in to the admin GUI with the local admin path (password + 2FA/passkey). This is the
   break-glass path; it does not depend on any organisation IdP, app SSO policy or admin SSO
   link/provider.
2. Go to **Enterprise SSO → SSO policy** and set the org/app policy to `optional`, or delete
   the policy row. App users with verified domains can then use local password login again.
   Alternatively disable/delete the broken provider; a disabled provider makes `required`
   inactive for domains it no longer accepts.
3. If the IdP is down, tell affected app users to use the local password path while the
   policy is optional. If the IdP is healthy but one provider is misconfigured, disable only
   that provider and keep other providers/policy intact.
4. After recovery, run **Test**, verify one linked user and one JIT user (if JIT is enabled),
   then re-enable and restore the policy. Record the incident and the audit entries.

**When policy is not enforcing:** confirm the effective policy row is `required`, the
user's domain is verified, the correct organisation is active, and an enabled provider
exists whose `allowed_email_domains` includes the domain. `required` cannot be saved without
a verified domain/enabled provider. The public `/auth/sso/{app_id}/providers` and
`/app-config/{app_id}` responses expose `sso_required` for the login page.

## OIDC/SAML key and certificate rotation checklist

- [ ] Back up database and keyring; record current key versions and provider fingerprints.
- [ ] Rotate IdP-side secret/certificate; keep an overlap window where supported.
- [ ] Update provider via GUI/API; never paste secrets into tickets or logs.
- [ ] Run **Test**. For OIDC verify discovery/JWKS issuer consistency; for SAML verify
      metadata entity/SSO/ACS and signing cert count.
- [ ] Verify one existing linked user and one new/JIT user per provider.
- [ ] Remove old IdP secret/certificate only after successful logins and audit review.
- [ ] For encryption-key rotation, run `reencrypt-sso`/`make reencrypt-sso` and verify the
      migrated count before removing the previous key; keep the previous key available until
      every row is on the new version.

## Incident response

- **Suspected token/assertion acceptance:** disable the provider immediately, set policy to
  `optional`, preserve admin/audit logs, and follow SECURITY.md private reporting. Do not
  include tokens, client secrets or assertions in public channels.
- **IdP compromise:** disable provider, revoke/rotate client secret/certificates, ask the IdP
  to revoke sessions, review linked external identities, invalidate local sessions/tokens
  for affected users as needed, and re-verify metadata.
- **Domain ownership dispute:** pause the provider/policy, verify DNS TXT ownership, and
  transfer only after the losing organisation disables/deletes its provider and domain.
- **Lockout during an incident:** use the admin GUI break-glass login and the last-owner
  guard. Never remove the last owner; use the org-bound owner key or super-admin key to
  re-add another owner before rotation.
- **Audit:** filter Activity Logs for `ADMIN_ACTION` and SCIM actions; the admin mutation
  middleware records provider, domain, policy, membership and SCIM token changes, never
  request bodies or secrets. Re-encryption writes only ciphertext/key-version columns and
  logs the migrated count (dry-run writes nothing).

## Rollback and upgrade

- Migrations are additive (`20261238` for domains/providers/policy; prior v2.0 migrations
  remain). Apply `make migrate-up` after a backup; roll back the binary to the previous
  release if needed. The new tables are safe to leave in place.
- Dropping SSO tables requires the dedicated rollback guidance in the
  [migrations guide](22-migrations.md); do not drop them as a first response to an IdP
  outage — fix the provider/policy through the GUI/API instead.
- SAML SP-signed AuthnRequests, encrypted assertions, SLO and IdP-initiated login are not
  implemented; do not promise them to IdP owners. For escalation, capture the failing
  flow's request id/time/provider id and the **Test** result (never a token/secret).

## Redis state and replay protection in HA

All API instances must use the **same Redis** (one instance or an HA pair, same `REDIS_DB`).
The API does not start without Redis, and the state below has no process-local fallback:

| State | Store label | When Redis does not answer |
|---|---|---|
| OIDC/SAML login state (app and admin GUI SSO) | `sso_login` | Start and callback return `503`; unconsumed state stays valid until its TTL |
| Google, Facebook and GitHub login and account-linking state | `social_login` | Start and callback return `503`; unconsumed state stays valid until its TTL |
| One-time `sso_code` | `sso_exchange` | Exchange returns `503` |
| SAML IdP login transaction | `saml_idp_login` | SSO start, login page and completion return `503` |
| Assertion, signed AuthnRequest and LogoutRequest IDs | `saml_replay` | The message is refused with `503`; no assertion is accepted or released |
| Admin GUI session | `admin_session` | GUI returns `503`; the session cookie is kept |
| Step-up marker and pending 2FA step-up | `admin_step_up`, `admin_step_up_pending` | The sensitive action is refused with `503` |

Every `503` above carries `Retry-After`. Each Redis operation is bounded to about three
seconds. Repeating the request works when the state had not been consumed yet; if Redis
failed after the state was consumed (for example during the assertion replay check), the
user starts sign-in again. An invalid, expired or replayed message still returns `400`; social
login instead redirects to the frontend with `error=Invalid state`, as before.

`RATE_LIMIT_REDIS_FAILURE_MODE=fallback` affects rate-limit counters only. There is no
setting that makes the state above fall back to memory.

**Requirements**

- Use `maxmemory-policy noeviction`. Evicting a `saml:assertion:*` key would allow a replay.
- Redis replication is asynchronous, so a failover can lose the last writes. Lost login
  state only means signing in again, but a lost replay record could allow one replay within
  the assertion lifetime. Use `min-replicas-to-write` where that matters.
- Do not flush Redis or restore an old snapshot while assertions may still be valid
  (about 15 minutes).

**Monitoring.** `shared_state_errors_total{store,operation}` counts refused operations and
`shared_state_rejections_total{store,reason}` counts missing and replayed state. The log line
`[shared-state] failing closed: store=... operation=... class=...` and the audit reason
`state_store_unavailable` contain no nonces, codes, assertion IDs or Redis addresses.

**Rollout and rollback.** There is no migration, no new setting and no change to Redis keys
or values, so old and new instances can run side by side and a rollback is a redeploy of the
previous image. Previous versions also refuse these requests during an outage, but organisation
SSO reports them as `400` and the admin GUI signs the admin out. Social login is the exception:
versions up to 2.6.0 fall back to process memory, so single use across instances during an
outage is guaranteed only once every instance runs a later version.
