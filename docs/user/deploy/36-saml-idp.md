# SAML 2.0 identity provider for applications

This guide covers the application-scoped SAML IdP from v2.6. It lets the Auth API publish
IdP metadata, register SAML service providers, complete SP-initiated SSO with signed
assertions and respond to SP-initiated Single Logout requests. The browser login page uses
the existing Auth API login/2FA/passkey endpoints; the access token is exchanged for a
signed SAML response only for the registered application and SP.

| Requirement | Notes |
|---|---|
| Migration | `20261241_add_saml_idp_foundation` (`make migrate-up`) |
| Encryption | `WEBHOOK_SECRET_ENCRYPTION_KEY` must be configured; signing private keys use the existing keyring |
| Public URL | `PUBLIC_URL` must be the externally reachable API URL used in metadata, SSO and SLO URLs |
| Redis | Required fail-closed for SAML login transactions, AuthnRequest/LogoutRequest replay and assertion ID consumption |
| Development exception | `SAML_IDP_ALLOW_INSECURE_SP_URLS=true` permits `http://localhost`/loopback ACS/SLO/entity URLs; keep false in production |

## Configure an application

Use the admin API at `/admin/apps/{app_id}/saml-idp` or the admin GUI at **SAML IdP**.
Both require the normal admin API key/organisation scope; the GUI additionally uses the
normal admin session and CSRF protection.

```bash
curl -sS -X PUT "$BASE/admin/apps/$APP/saml-idp" \
  -H "X-Admin-API-Key: $ADMIN_API_KEY" \
  -H "X-App-ID: $APP" \
  -H "Content-Type: application/json" \
  -d '{"enabled":true}'
```

The first enable generates a 2048-bit RSA key and self-signed certificate, encrypts the
private key and stores only public metadata material for display. Leave `entity_id` empty
to use the metadata URL as the IdP entity ID, or supply an absolute https entity ID.

| Admin API route | Purpose |
|---|---|
| `GET /admin/apps/{app_id}/saml-idp` | Configuration, metadata/SSO/SLO URLs, public certificate metadata |
| `PUT /admin/apps/{app_id}/saml-idp` | Enable/disable and optional entity-ID override |
| `POST /admin/apps/{app_id}/saml-idp/rotate-key` | Rotate signing key with overlap |
| `GET /admin/apps/{app_id}/saml-idp/service-providers` | List registered SPs |
| `POST /admin/apps/{app_id}/saml-idp/service-providers` | Register an SP |
| `GET/PUT/DELETE /admin/apps/{app_id}/saml-idp/service-providers/{provider_id}` | Read, replace or delete one SP |

Public metadata:

```bash
curl -sS "$BASE/saml/idp/$APP/metadata"
```

The metadata endpoint needs no `X-App-ID` or admin key, returns
`application/samlmetadata+xml`, and exposes only public certificates. During a key-rotation
overlap it contains both the current and previous signing certificates; the previous
certificate disappears from metadata after the overlap window (24 hours). The IdP metadata
advertises HTTP-Redirect and HTTP-POST SSO bindings and both SLO bindings.

## Service-provider registration

Register either explicit SP values or SP metadata:

```json
{
  "name": "Example SP",
  "entity_id": "https://sp.example.test/entity",
  "acs_url": "https://sp.example.test/acs",
  "slo_url": "https://sp.example.test/slo",
  "name_id_format": "persistent",
  "attribute_mapping": {
    "email": "email",
    "givenName": "givenName",
    "familyName": "familyName",
    "name": "name"
  },
  "enabled": true
}
```

`metadata_xml` may be supplied instead of explicit entity/ACS/SLO values (or alongside them,
in which case values must agree). Imported metadata is size-limited to 1 MiB, rejects DTD
and entity declarations, requires an `SPSSODescriptor` and ACS URL, validates X.509 signing
certificates and stores the raw metadata plus extracted signing certificates. An SP entity
ID is unique within an application; duplicates return `409`.

NameID formats are `persistent`, `emailAddress` and `transient`. The public metadata
advertises all three. The per-SP registration format is the default; a supported
`NameIDPolicy` format in the AuthnRequest overrides it. Persistent is the stable user ID
and is the default; emailAddress uses the account email only when explicitly selected;
transient generates a fresh value per assertion. Attribute mapping is limited to the
documented email/name keys; group and role assertions remain admin-owned (IdP-asserted
entitlements are a v2.7 candidate).

## SP-initiated SSO

The public endpoints are:

| Endpoint | Purpose |
|---|---|
| `GET/POST /saml/idp/{app_id}/sso` | Accept an AuthnRequest (HTTP-Redirect or HTTP-POST). A valid request starts a browser-bound login transaction and redirects to the login page rather than issuing an assertion directly. |
| `GET /saml/idp/{app_id}/login?state=...` | Browser login page. It calls the normal `/login`, `/2fa/*` and `/passkey/login/*` APIs and submits the resulting access token to the completion endpoint. |
| `POST /saml/idp/{app_id}/sso/complete` | Requires a normal user access token (`Authorization: Bearer`) whose application matches `app_id`, plus the HttpOnly SAML state cookie. It validates the user, access token and transaction, then returns the signed SAML Response HTML form for the registered ACS URL. |

The AuthnRequest is matched to the registered SP entity ID in that application. The
requested ACS URL must be the registered ACS URL; unknown/disabled SPs, wrong ACS URLs,
mismatched destinations, invalid timestamps and unknown SAML versions fail before an
assertion is created. Signed AuthnRequests are signature-verified with the SP signing
certificates imported from metadata. The assertion includes audience, recipient,
`InResponseTo`, `NotBefore`/`NotOnOrAfter` and a unique assertion ID; the response and
assertion are signed with the current IdP key. Assertion IDs are consumed in the shared
Redis replay store before the response is released. Signed AuthnRequest and LogoutRequest
IDs are also recorded in that store.

The user must be active, have a verified email and still have access to the application.
Inactive/unverified users, revoked app access and tokens from another application receive
a generic completion error. The SAML login page handles password login, TOTP/email/SMS/
backup-email/recovery 2FA, passkey 2FA and passwordless passkey login by calling the
existing public Auth API endpoints; those endpoints retain their normal brute-force, IP
rule, SSO-policy, rate-limit and session checks.

## SP-initiated Single Logout (SLO)

`GET/POST /saml/idp/{app_id}/slo` validates a signed LogoutRequest from a registered SP.
The SP must have an SLO URL and signing certificates imported from its metadata. On
success the IdP returns a signed LogoutResponse to the registered SLO endpoint using the
request binding. Replayed LogoutRequests are rejected by the shared replay store. The
local Auth API/JWT session remains authoritative and is not modified by this endpoint;
IdP-initiated SAML and upstream IdP SLO remain deferred.

## Audit events

Successful and failed SSO and SLO operations are recorded as `SAML_IDP_SSO` and
`SAML_IDP_SLO` activity events. Details include the SP entity ID, request ID, result and
failure reason; access tokens, private keys, NameIDs and session secrets are not written to
audit details.

## Key rotation

Rotating the app key creates a new key/certificate immediately and keeps the previous
public certificate in metadata for the overlap window. New assertions and LogoutResponses
are signed with the current key only. Private keys are encrypted at rest with
`WEBHOOK_SECRET_ENCRYPTION_KEY` (and its configured previous version during keyring
rotation), are never returned by the admin API or GUI and are never written to logs or
metadata. Retired certificates are not advertised after the overlap and an SP that trusts
only the retired certificate rejects assertions signed by it.

**Rotate the signing key**

1. Start the rotation in **SAML IdP** or with `POST /admin/apps/{app_id}/saml-idp/rotate-key`.
   New assertions use the new key at once.
2. Have every SP reload the metadata right away. An SP that reads metadata only by hand refuses
   sign-in until it has the new certificate, so plan the change with its owner.
3. Complete one login per SP. The old certificate leaves the metadata after 24 hours.

If the key may be compromised, also tell each SP to remove the old certificate immediately.

**Rotate the encryption key.** Signing keys are encrypted with `WEBHOOK_SECRET_ENCRYPTION_KEY`. With
both the new and the previous key configured, run `go run ./cmd/reencrypt-sso -dry-run` and then
`make reencrypt-sso`. SPs are not affected. Without this step the IdP stops working when the previous
key is removed. See the [operations runbook](26-runbook.md#rotating-webhook_secret_encryption_key).

## Security and rollback

- Only admin API keys with the appropriate `apps` read/write scope (or the static admin key)
  and the active organisation scope can change SAML configuration.
- `SAML_IDP_ALLOW_INSECURE_SP_URLS=true` permits loopback SP URLs only for development;
  keep false in production. SP metadata/ACS/SLO URLs are always checked against the
  registration; an assertion is never sent to an unregistered ACS URL.
- Private signing keys are encrypted at rest and metadata exposes only public certificates.
  The shared Redis store is fail-closed for login transactions, request replay and assertion
  ID consumption; Redis loss rejects rather than falling back to process-local state.
- SPs may use the HTTP-POST binding without an entry in `CORS_ALLOWED_ORIGINS`.
- Assertions carry no client IP address, because it is unreliable behind proxies.
- The migration is additive. To roll back the feature, disable the app SAML IdP and apply
  `20261241_add_saml_idp_foundation_rollback.sql` only after deciding that the new rows are
  no longer needed. No existing application, OIDC, SSO, SCIM or credential row is changed.
- The metadata-advertised `/sso` and `/slo` endpoints are implemented in v2.6; IdP-initiated
  SAML and upstream IdP SLO remain deferred.
