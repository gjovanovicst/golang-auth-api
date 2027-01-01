# Auth API SDKs v0.2.0 — 2027-01-01

**Released: public SDK 0.2.0 parity, async Python, backend admin/SCIM clients and tokenless npm OIDC publishing.**

This additive minor release targets Auth API **v2.4.0** (public API-compatible with the
v2.2.0 target of SDK 0.1.0). The accompanying server release **v2.5.0** contains no server
API, configuration or schema changes from v2.4.0. Existing 0.1.x method calls remain
source-compatible; no server migration is required for the SDKs.

## Packages

| SDK | Install | Tag |
|---|---|---|
| Go | `go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.2.0` | `sdk/go/v0.2.0` |
| TypeScript | `npm install @gjovanovicst/auth-api-client@0.2.0` | `sdk/ts/v0.2.0` |
| Python | `pip install gj-auth-api-client==0.2.0` | `sdk/python/v0.2.0` |

The Go module tag also exposes the backend-only `sdk/go/authadmin` and
`sdk/go/authadmin/scim` packages. Server tags (`v*`) and SDK tags (`sdk/<lang>/v*`) remain
independent; the accompanying server release is v2.5.0, while this SDK release does not
itself publish server artifacts.

## Highlights

### Public SDK 0.2 parity

- Go, TypeScript and Python add magic-link `request`/`verify` methods and passkey
  list/rename/delete management, with optional `app_id`/organization overrides where
  applicable.
- Typed passkey models, validation, unit tests, parity-manifest entries and live contract
  coverage for magic-link verify and passkey listing.
- Existing 0.1.x methods and storage behavior are unchanged.

### Python async client

- `gj_auth_api.asyncio.AsyncAuthClient` uses `httpx.AsyncClient` and mirrors the sync
  client's I/O method surface with shared models, errors, token types and OIDC/JWKS helpers.
- Concurrent refresh calls share one in-flight refresh task; 401 responses still refresh
  once and retry. The sync `AuthClient` remains the default and unchanged.
- Async tests cover login/profile/refresh/logout, concurrent refresh, OIDC/JWKS and client
  shutdown.

### Backend-only Go admin and SCIM clients

- `sdk/go/authadmin` covers organisation CRUD/admin membership, team CRUD/members/role
  grants, user export/import/memberships/trusted-device revoke, SCIM token lifecycle and
  webhook endpoint/delivery/redelivery helpers.
- Optional `X-Organization-ID` per client or per call, secret-safe errors and redaction of
  an echoed admin key. Unsafe mutations are never retried automatically.
- `sdk/go/authadmin/scim` adds SCIM discovery, Users/Groups list/search/get/create/replace/
  patch/delete, filter/pagination, optional `If-Match` and token-redacting error decoding.
- Both clients ship with unit tests, route-inventory tests and disposable-organisation
  contract tests. SCIM Bulk is explicitly unsupported and deferred.

### Release and contract gates

- npm publishing moves to GitHub OIDC trusted publishing (Node 24, npm CLI 11.5.1+,
  setup-node v7, no `NODE_AUTH_TOKEN`/`NPM_TOKEN` in the workflow), retaining provenance and
  tag/version checks.
- Shared SDK contract, admin and SCIM suites run in the `SDK Contract` CI job; SDK 0.2
  versions are aligned across package metadata and User-Agent strings.
- SDK guides, compatibility matrix, security boundaries and release instructions updated.

## Security and boundaries

- Admin API keys and SCIM bearer tokens are backend-only. Browser-oriented TypeScript,
  Python and public `authapi` packages never accept or expose them.
- Admin/SCIM clients return one-time plaintext secrets (webhook signing, SCIM tokens) to
  the caller without logging or caching them; callers must store them in a secret manager.
- The admin client exposes the documented initial surface, not every `/admin/*` route;
  organisation AI operations remain outside the admin/client SDK.
- SCIM Bulk and Java/.NET SDKs are deferred. Java/.NET stay demand-gated until concrete
  adoption and an owner exist.

## Upgrade

No server deployment or database migration is needed for this SDK release.

- **Go:** update the pinned module to `v0.2.0`. New admin/SCIM imports are additive.
- **TypeScript:** update `@gjovanovicst/auth-api-client` to `0.2.0`; the package remains
  ESM + CJS and Node 20+ runtime compatible. The release workflow itself uses Node 24 and
  npm CLI 11.5.1+.
- **Python:** update `gj-auth-api-client` to `0.2.0`; `AuthClient` is unchanged and
  `AsyncAuthClient` is available from `gj_auth_api.asyncio`.

## Verification

- `make sdk-check`, `make ts-check`, `make python-sdk-check`, `make sdk-parity`
- `make contract-fixture && make sdk-contract` (public Go/TS/Python plus backend admin/SCIM
  contract suites, PostgreSQL/Redis/API)
- SDK docs build and linkcheck; TypeScript `npm pack --dry-run`; Python
  `python -m build` wheel/sdist
- After tag/publish: inspect the npm/pypi package pages, verify npm provenance, check the
  pinned Go module download, and confirm the release workflows succeeded

## Released verification

1. All three SDK tags (`sdk/go/v0.2.0`, `sdk/ts/v0.2.0`, `sdk/python/v0.2.0`) were pushed from
   `main`; the Go module proxy reports `v0.2.0`, PyPI reports `gj-auth-api-client==0.2.0`
   (wheel + sdist), and npm reports `@gjovanovicst/auth-api-client@0.2.0` with an SLSA
   provenance attestation.
2. The npm publish ran through OIDC trusted publishing after the workflow was moved to
   `setup-node@v7` and the `setup-node` auth-token placeholder was removed. The first failed
   tag was deleted before re-tagging; no 0.2.0 package was published by the failed attempt.
3. The legacy `NPM_TOKEN` GitHub secret has been removed. The remaining legacy granular npm
   token still requires a maintainer web/2FA revocation in npm account settings; until that
   is done this cleanup item stays tracked in #209.

The previous SDK release notes are at [sdk-v0.1.0.md](sdk-v0.1.0.md).
