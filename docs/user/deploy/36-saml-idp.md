# SAML 2.0 identity provider for applications

This guide covers the application-scoped SAML IdP foundation from v2.6. It lets the Auth
API publish IdP metadata, register SAML service providers and rotate an application's
signing key. The browser SP-initiated SSO/SLO assertion flow is delivered in the next
v2.6 slice; until that slice lands, the metadata-advertised `/sso` and `/slo` paths return
404.

| Requirement | Notes |
|---|---|
| Migration | `20261241_add_saml_idp_foundation` (`make migrate-up`) |
| Encryption | `WEBHOOK_SECRET_ENCRYPTION_KEY` must be configured; signing private keys use the existing keyring |
| Public URL | `PUBLIC_URL` must be the externally reachable API URL used in metadata, SSO and SLO URLs |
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
certificate disappears from metadata after the overlap window (24 hours).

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
advertises all three; the per-SP registration selects the format for the future assertion
flow. Attribute mapping is limited to the documented email/name keys; group and role
assertions remain admin-owned (IdP-asserted entitlements are a v2.7 candidate).

## Key rotation

Rotating the app key creates a new key/certificate immediately and keeps the previous
public certificate in metadata for the overlap window. Private keys are encrypted at rest
with `WEBHOOK_SECRET_ENCRYPTION_KEY` (and its configured previous version during keyring
rotation), are never returned by the admin API or GUI and are never written to logs or
metadata. Retired certificates are not advertised after the overlap; a future assertion
flow must sign only with the current key.

## Security and rollback

- Only admin API keys with the appropriate `apps` read/write scope (or the static admin key)
  and the active organisation scope can change SAML configuration.
- SP URLs must be HTTPS; HTTP is accepted only for loopback development hosts with
  `SAML_IDP_ALLOW_INSECURE_SP_URLS=true`.
- The migration is additive. To roll back the feature, disable the app SAML IdP and apply
  `20261241_add_saml_idp_foundation_rollback.sql` only after deciding that the new rows are
  no longer needed. No existing application, OIDC, SSO, SCIM or credential row is changed.
- The `/sso` and `/slo` paths advertised in metadata are implemented in the follow-up v2.6
  assertion slice; do not enable a production SP against them until that slice is released.
