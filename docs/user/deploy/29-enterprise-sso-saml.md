# Enterprise SSO (SAML 2.0)

**Status:** v2.1 federation work. SAML IdP metadata import, per-provider SP metadata,
AuthnRequest redirect and ACS response validation/JIT are implemented. The owner-facing
[Enterprise SSO admin GUI](31-enterprise-sso-admin-gui-idp-setup.md) and policy enforcement
are available. SAML single logout, IdP-initiated login and SCIM completion remain in the
v2.1 milestone.

For the reverse direction — the Auth API acting as a SAML 2.0 identity provider for
applications — see [SAML IdP for applications](36-saml-idp.md).

## Configure via the admin API

Use an admin key scoped to the organisation (global key + `X-Organization-ID`, or an
organisation-bound key). The IdP metadata is validated on import; invalid XML, DOCTYPE/
ENTITY declarations, oversized metadata, missing signing certificates and invalid
endpoints are rejected.

```bash
BASE=http://localhost:8080
ORG=00000000-0000-0000-0000-000000000001
ADMIN="X-Admin-API-Key: <admin-key>"

curl -sS -X POST "$BASE/admin/organizations/$ORG/sso-providers/saml" \
  -H "$ADMIN" -H 'Content-Type: application/json' --data-binary @- <<'JSON'
{
  "name": "Corp SAML IdP",
  "enabled": true,
  "jit_enabled": true,
  "allowed_email_domains": ["example.com"],
  "idp_metadata_xml": "<EntityDescriptor ...>...</EntityDescriptor>",
  "name_id_format": "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
}
JSON
```

The response includes the provider-specific URLs to register at the IdP:

- `saml_metadata_url` → `GET /auth/sso/saml/metadata/{provider_id}`: SP metadata
- `saml_acs_url` → `POST /auth/sso/saml/{provider_id}/acs`: Assertion Consumer Service
- `saml_idp_entity_id`, `saml_sso_url`, `saml_slo_url`, `saml_signing_certificates`

`name_id_format` defaults to emailAddress. `allowed_email_domains` must be DNS-verified
under the organisation (using `POST/…/domains` and the TXT verification flow). JIT is off by
default. Update with `PUT /admin/organizations/{id}/sso-providers/{provider_id}/saml`
(empty `idp_metadata_xml` keeps the stored metadata); validate stored metadata/certs with
`POST …/test`.

## Login flow

```text
GET  /auth/sso/{app_id}/providers                    # enabled OIDC + SAML providers
GET  /auth/sso/{app_id}/{provider_id}/start?redirect_uri=...
     -> 302 to IdP SSO with AuthnRequest + RelayState
POST /auth/sso/saml/{provider_id}/acs                # IdP posts SAMLResponse
     -> 302 to <redirect_uri>?sso_code=<short-lived-code>
POST /auth/sso/exchange {"code":"<sso_code>"}        # access/refresh tokens
```

The same `GET /auth/sso/{app_id}/providers` and start endpoints serve OIDC and SAML; the
service dispatches on `provider.kind`. SAML uses `HTTP-Redirect` binding for the
AuthnRequest and `HTTP-POST` for the response. `redirect_uri` must be allow-listed
(`ALLOWED_REDIRECT_DOMAINS`). The ACS response is browser-bound through an opaque,
single-use `RelayState`/state cookie and creates the same short-lived one-time `sso_code` as
OIDC; access/refresh tokens never appear in the ACS/frontend redirect.

## Security controls

- IdP metadata is imported by an authenticated org admin and parsed with size,
  DOCTYPE/ENTITY and X.509 certificate checks.
- The response is verified with `crewjam/saml`: IdP XML signature, issuer, destination,
  InResponseTo against the SP request ID, audience/conditions and clock validity; SAML 2.0
  HTTP-POST (and HTTP-POST-SimpleSign) responses are accepted. SHA-1 signatures are rejected.
- Assertion IDs are recorded in Redis for their validity window; replay is refused across
  API instances. The RelayState/transaction is single-use and browser-bound.
- Subject/identity rules are shared with OIDC: subject is the SAML NameID, email must be a
  verified domain (and the provider's allowed list), existing identities are linked by
  subject without changing their password, and JIT creates an org user + app membership +
  optional default team when enabled. Linking never crosses organisations.
- The IdP's browser `POST` to the ACS URL needs no entry in `CORS_ALLOWED_ORIGINS` (versions 2.1 to
  2.5 reject it with `403` without one).
- A client IP address in the assertion is not compared with the connection, because it is
  unreliable behind proxies and with IPv4/IPv6.
- `allow_idp_initiated` is false; unsolicited responses are refused.
- A callback failure returns a generic 400 (no assertion/token details) and clears the state
  cookie; successful logins issue normal tokens through `/auth/sso/exchange` and are audited
  with `method=sso` at exchange.

## Current limits

- Encrypted assertions are not supported (the SP has no decryption key configured); the IdP
  must send a signed assertion/response to the ACS.
- SP-signed AuthnRequests / SP certificates are not advertised; unsigned HTTP-Redirect
  AuthnRequests are used.
- Logout towards the upstream IdP (SLO), IdP-initiated login and SAML attribute mapping beyond the
  fixed email/name attribute names and nameID fallback are not implemented.
- SAML IdP metadata has no SP attribute-mapping GUI; configure the IdP to emit the email in
  `email`, `mail`, the WS-Federation email claim, the `urn:oid:0.9.2342.19200300.100.1.3`
  attribute, or as an email-format NameID.
- `20261231` rollback remains restore-from-backup + previous binary.
