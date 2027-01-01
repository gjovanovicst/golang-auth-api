# SDK parity and compatibility

The Go, TypeScript and Python SDKs are independently versioned clients for the public API.
This page is the compatibility matrix for the SDK 0.2.0 release line, targeting Auth API
**v2.4.0** (the public surface remains compatible with the v2.1.1+ security-patched line
and the v2.2.0 target of SDK 0.1.0). The v2.5.0 server release keeps the v2.4.0 API and
schema and is compatible with the 0.2.0 line. v2.6 only adds endpoints and an optional
`branding` object in the SSO provider list, so SDK 0.2.x works with it unchanged.

## Support matrix

| SDK | Version | Server target | Package | Release tag |
|---|---|---|---|---|
| Go | `0.2.0` | v2.4.0 | `github.com/gjovanovicst/golang-auth-api/sdk/go/authapi`, `.../authadmin`, `.../authadmin/scim` | `sdk/go/v0.2.0` |
| TypeScript | `0.2.0` | v2.4.0 | `@gjovanovicst/auth-api-client` | `sdk/ts/v0.2.0` |
| Python | `0.2.0` | v2.4.0 | `gj-auth-api-client` (`gj_auth_api`) | `sdk/python/v0.2.0` |

The 0.2.0 line adds the Tier C magic-link request/verify and passkey-management rows, the
Python async client (`gj_auth_api.asyncio.AsyncAuthClient`), and the backend-only Go admin
client (`github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin`) with its SCIM 2.0
subpackage (`.../sdk/go/authadmin/scim`). Existing 0.1.0 calls remain source-compatible;
the published 0.1.0 packages remain available.

SDK versions are independent of server versions. A server release does not implicitly
publish a client; each SDK release names the server API it targets. See
[sdk/README.md](https://github.com/gjovanovicst/golang-auth-api/tree/main/sdk) for the
release commands and npm/PyPI secret requirements.

## Tier parity

Legend: ✅ implemented and tested; `—` intentionally out of scope for that runtime;
❌ not covered in this release (tracked as a follow-up).

| Tier | Capability | Go | TypeScript | Python |
|---|---|---:|---:|---:|
| A | Register/verify/reset, password login/2FA challenge, refresh/logout, profile read | ✅ | ✅ | ✅ |
| A | TOTP setup/verify/enable/disable and 2FA login | ✅ | ✅ | ✅ |
| A | OIDC discovery, authorization URL/PKCE, code exchange, userinfo, JWKS, ID-token verification | ✅ | ✅ | ✅ |
| B | Profile update/email/password/initial-password/delete, social accounts | ✅ | ✅ | ✅ |
| B | Sessions list/revoke-one/revoke-all | ✅ | ✅ | ✅ |
| B | Email/SMS/backup-email 2FA, phone, recovery codes, trusted devices | ✅ | ✅ | ✅ |
| B | Activity list/get/event-types and JSON/CSV export with truncation | ✅ | ✅ | ✅ |
| B | Enterprise SSO providers, start URL and browser-bound `sso_code` exchange | ✅ | ✅ | ✅ |
| B | Webhook HMAC-SHA256 sign/verify over the raw body | ✅ | ✅ | ✅ |
| C | Social login start URL (browser navigation with `app_id`) | — | ✅ | — |
| C | Passkey login, passkey 2FA and passkey registration ceremonies | — | ✅ | — |
| C | Magic-link request/verify | ✅ | ✅ | ✅ |
| C | Passkey list/rename/delete management | ✅ | ✅ | ✅ |
| D | Admin API/SCIM backend clients (`sdk/go/authadmin`, `sdk/go/authadmin/scim`) | ✅ (backend-only) | — | — |
| D | Organisation AI operations | — | — | — |

Tier C is browser-bound: `navigator.credentials` and browser cookies cannot be replaced by
a server-side SDK call. The TypeScript helpers convert base64url JSON to `ArrayBuffer`
inputs and serialize browser credentials back to the API's JSON shape. Go and Python are
deliberately server-side clients and never accept private keys or browser admin keys.

The magic-link API is email request/verify and exposes no non-secret redirect URL, so
there is no URL helper; the 0.2.0 SDKs add the request/verify methods. Passkey management is
a plain authenticated API surface available in the 0.2.0 SDKs; only the WebAuthn
registration/login ceremonies remain browser-only (TypeScript helpers). Admin, SCIM and
organisation AI credentials remain intentionally excluded from all public browser SDKs.
The backend-only Go admin/SCIM clients are documented in [Go admin client](19-admin-go-sdk.md)
and [Go SCIM client](20-scim-go-client.md).

The v2.6 SAML IdP, admin SSO, step-up and SSO branding endpoints are for browsers and
administrators. No SDK covers them, and the public SDKs hold no SAML keys, admin keys or
provider secrets.

## Versioning and support policy

- SDKs follow Semantic Versioning independently from the server.
- Additive client coverage is a minor release; fixes are patches.
- Pre-1.0 SDKs still aim to keep published methods source-compatible. An unavoidable
  breaking change needs a new pre-1.0 minor (or 1.0) and prominent release notes.
- An SDK targeting server v2.4.0 works with v2.4.x patch releases and the API-compatible
  v2.5.0 server release. Its additive 0.1.0 surface remains compatible with the v2.2.0
  target line and v2.1.1+ security-patched server releases, and it does not rely on private
  endpoints.
- Supported SDK line for this release: `0.2.x`; server support policy remains in
  [SECURITY.md](https://github.com/gjovanovicst/golang-auth-api/blob/main/SECURITY.md).
- SDK release tags are `sdk/go/v*`, `sdk/ts/v*` and `sdk/python/v*`; server tags are `v*`
  and never trigger SDK publishing.

## Verification

| Gate | Command |
|---|---|
| Go SDK unit tests | `make sdk-check` |
| TypeScript SDK checks | `make ts-check` |
| Python SDK unit tests | `make python-sdk-check` |
| Go/TS method parity manifest | `make sdk-parity` |
| Shared live contract (Go + TS + Python + Go admin/SCIM) | `make contract-fixture && make sdk-contract` |
| Server docs | `python scripts/build_user_docs.py` + linkcheck |

The CI jobs are `Go SDK`, `TypeScript SDK`, `Python SDK`, `SDK Contract` and the normal
server `Test`/`Build`/`Security Scan` jobs. The live contract uses one generated fixture
(see [sdk/contract/README.md](https://github.com/gjovanovicst/golang-auth-api/tree/main/sdk/contract))
and never needs a hosted IdP, SMTP server or real admin key.
