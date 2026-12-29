# Auth API SDKs v0.1.0 — 2026-12-29

First public release of the independently versioned Go, TypeScript and Python SDKs,
targeting Auth API **v2.2.0** (compatible with v2.1.1+ including the webhook destination
security patch).

## Packages

| SDK | Install | Tag |
|---|---|---|
| Go | `go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.1.0` | `sdk/go/v0.1.0` |
| TypeScript | `npm install @gjovanovicst/auth-api-client@0.1.0` | `sdk/ts/v0.1.0` |
| Python | `pip install gj-auth-api-client==0.1.0` | `sdk/python/v0.1.0` |

The TypeScript package ships ESM/CJS, declarations, source maps and generated API schema
types; the Go module remains dependency-free; the Python package is synchronous, typed and
uses `httpx` + `PyJWT[crypto]`. SDK versions are independent of server release tags.

## Included

- Auth core, email verification, password reset, token refresh/logout and token storage.
- TOTP/2FA login, email/SMS/backup-email enablement, recovery codes, phone and trusted
  devices; the disable-2FA API now sends the required verification code without breaking
  existing call signatures.
- OIDC relying-party helpers and ID-token verification, plus enterprise SSO provider
  discovery, start URL construction and browser-bound `sso_code` exchange.
- Profile, social-account and session self-service; activity-log list/get/event-types and
  JSON/CSV export with truncation semantics.
- HMAC-SHA256 webhook payload sign/verify helpers (raw-body, constant-time).
- TypeScript browser helpers: social-login start URL (with `app_id` query), WebAuthn passkey
  login, 2FA and registration ceremonies with browser-only input/output conversion; tested
  with mocked browser `navigator.credentials`.
- Shared live contract fixture/scenarios for all three SDKs and a Go/TS method-parity manifest.
- Python public API client with typed models, token store, refresh-once/thread-safety,
  OIDC/ID-token verification, SSO, 2FA, activity export and webhook HMAC helpers.
- v2.3 docs: Go/TypeScript/Python guides, Python SDK scope and browser/admin boundaries.

## Boundaries

Admin API, SCIM, organisation AI operations and passkey management/list/rename/delete are
not part of this release. WebAuthn/passkey ceremonies and social start navigation are
browser-only (TypeScript helpers); the Go and Python SDKs intentionally cover server-side
APIs and never handle private keys. Browser-oriented SDKs never accept admin keys.

## Verification

- `make sdk-check`, `make ts-check`, `make python-sdk-check`, `make sdk-parity`
- `make contract-fixture && make sdk-contract` against PostgreSQL/Redis + API
- TypeScript `npm pack --dry-run`; Go module tag and pinned download after release; Python
  `python -m build` wheel/sdist and PyPI trusted publish after tag
