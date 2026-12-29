# Auth API SDKs v0.1.0 — 2026-12-29

First public release of the independently versioned Go and TypeScript SDKs, targeting
Auth API **v2.2.0** (compatible with v2.1.1+ including the webhook destination security
patch).

## Packages

| SDK | Install | Tag |
|---|---|---|
| Go | `go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.1.0` | `sdk/go/v0.1.0` |
| TypeScript | `npm install @gjovanovicst/auth-api-client@0.1.0` | `sdk/ts/v0.1.0` |

The TypeScript package ships ESM/CJS, declarations, source maps and generated API schema
types; the Go module remains dependency-free. SDK versions are independent of server
release tags.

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
- Shared live contract fixture/scenarios and method-parity manifest for both SDKs.
- v2.3 docs: Go/TypeScript guides, Python SDK scope and browser/admin boundaries.

## Boundaries

Admin API, SCIM, organisation AI operations and browser WebAuthn/social start helpers are
not part of this release; browser-oriented SDKs never accept admin keys.

## Verification

- `make sdk-check`, `make ts-check`, `make sdk-parity`
- `make contract-fixture && make sdk-contract` against PostgreSQL/Redis + API
- TypeScript `npm pack --dry-run`; Go module tag and pinned download after release
