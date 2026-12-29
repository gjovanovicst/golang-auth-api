# SDK releases

The Go, TypeScript and Python SDKs version independently from the server. They are distributed
from this repository under independent release tags and a shared compatibility policy.

## Current SDKs

| SDK | Source version | Server API target | Release tag | Install after release |
|---|---|---|---|---|
| Go | `0.1.0` | v2.2.0 | `sdk/go/v0.1.0` | `go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.1.0` |
| TypeScript | `0.1.0` | v2.2.0 | `sdk/ts/v0.1.0` | `npm install @gjovanovicst/auth-api-client@0.1.0` |
| Python | `0.1.0` | v2.2.0 | `sdk/python/v0.1.0` | `pip install gj-auth-api-client==0.1.0` |

The server release tags (`vX.Y.Z`) and SDK tags (`sdk/<lang>/vX.Y.Z`) are separate. A server
release does not implicitly publish a client; a client release declares the server API
version it targets in its release notes.

The full per-tier support matrix and known 0.1.0 gaps are in
[SDK parity and compatibility](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/user/integrate/18-sdk-compatibility.md).

## Versioning policy

- SDK versions follow Semantic Versioning independently of the server.
- Additive SDK API/client coverage is a minor release; fixes are patches.
- Pre-1.0 SDKs are still expected to keep published methods source-compatible; any
  unavoidable breaking change needs a new minor (or 1.0) and prominent release notes.
- The server patch/minor compatibility promise is unchanged: an SDK targeting a server
  minor works with its patch releases and does not rely on private endpoints.

## Release procedure

1. Update the SDK version in `sdk/ts/package.json` (and any Go-facing version metadata),
   the compatibility table above and `docs/releases/sdk-vX.Y.Z.md`.
2. Run the normal CI plus the live contract suite:
   `make contract-fixture && make sdk-contract`.
3. Merge the release PR; then, from `main`, create the independent tag(s):
   ```bash
   git tag -a sdk/ts/v0.1.0 -m "TypeScript SDK 0.1.0"
   git tag -a sdk/go/v0.1.0 -m "Go SDK 0.1.0"
   git tag -a sdk/python/v0.1.0 -m "Python SDK 0.1.0"
   git push origin sdk/ts/v0.1.0 sdk/go/v0.1.0 sdk/python/v0.1.0
   ```
4. Pushing `sdk/ts/v*` runs `.github/workflows/sdk-release.yml` and publishes the npm
   package with provenance; `sdk/python/v*` publishes `gj-auth-api-client` to PyPI
   through trusted publishing (environment `pypi`); `sdk/go/v*` runs its Go verification
   job and makes the module tag available to the Go module proxy.
5. Verify the npm/PyPI packages and a pinned Go module download; keep the tags immutable.

### Required npm secret and PyPI publisher

The TypeScript publish job uses `NPM_TOKEN` (a granular npm token allowed to publish
`@gjovanovicst/auth-api-client`) and GitHub OIDC provenance. Configure it as a repository
secret before pushing the TypeScript tag. If the secret is unavailable, prepare the
release locally with `cd sdk/ts && npm run check && npm pack` and have a maintainer publish
with `npm publish --access public` after `npm login`; document that the manual fallback
does not have provenance.

The Python publish job uses PyPI trusted publishing and therefore requires a trusted
publisher configured for this repository/workflow/environment `pypi` (or a maintainer can
publish the built wheel/sdist manually with `twine` after PyPI login). The manual fallback
does not have the CI provenance guarantees.

### TypeScript package

`private` is removed; the package is `@gjovanovicst/auth-api-client`, ESM + CJS +
declarations/source maps, public on npm. `npm pack --dry-run` is the packaging check.

### Go module

The nested module is `github.com/gjovanovicst/golang-auth-api/sdk/go`; its package import
is `.../sdk/go/authapi`. Go module tags use the subdirectory form
`sdk/go/vMAJOR.MINOR.PATCH`. There is no registry publish step: pushing the tag is the
release, and `go get .../sdk/go/authapi@v0.1.0` pins it.

### Python package

The source package is `sdk/python`, distribution `gj-auth-api-client` (import
`gj_auth_api`). `python -m build` produces the wheel/sdist; the release workflow publishes
via PyPI trusted publishing from the `sdk/python/v*` tag.

## Release notes

SDK release notes live in `docs/releases/sdk-vX.Y.Z.md`; the latest prepared notes are
[`docs/releases/sdk-v0.1.0.md`](../docs/releases/sdk-v0.1.0.md).
