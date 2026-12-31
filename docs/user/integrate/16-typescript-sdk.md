# TypeScript client

Compatibility and per-tier coverage: [SDK parity and compatibility](18-sdk-compatibility.md).

A dependency-free TypeScript client for the public API, shipped as ESM + CJS with type
declarations. It uses the platform `fetch` and Web Crypto, so it runs in browsers,
Node 20+, Deno and edge runtimes.

The package lives in `sdk/ts` and is published as `@gjovanovicst/auth-api-client` by the
SDK release workflow (`sdk/ts/vX.Y.Z` tags). The 0.2.0 client targets server API v2.4.0.
For local development:

```bash
cd sdk/ts
npm ci
npm run build          # dist/esm, dist/cjs, dist/types

# in your app after the npm release:
npm install @gjovanovicst/auth-api-client@0.2.0

# or against this checkout:
npm install ../../path/to/sdk/ts
```

```ts
import { AuthClient } from "@gjovanovicst/auth-api-client";

const client = new AuthClient({
	baseUrl: "https://auth.example.com",
	appId: "00000000-0000-0000-0000-000000000001",
	// storage: new WebStorageTokenStorage(localStorage) — the default is in-memory
});
```

Every call returns a promise; every request carries `X-App-ID`. Pass `{ signal }` as the
last argument of any method to cancel it.

## Log in

```ts
const result = await client.login("user@example.com", "Str0ng!Passw0rd");

if (result.challenge) {
	const code = await askTheUser();
	await client.verify2FALogin(result.challenge.tempToken, code);
}

const user = await client.profile();
```

Tokens live in a `TokenStorage` (`load` / `save` / `clear`). `MemoryTokenStorage` is the
default; `WebStorageTokenStorage` persists them in `localStorage`, which any script on
the origin can read — use it only if that trade-off is acceptable, otherwise keep tokens
in memory and proxy through your backend.

When a request answers `401` and a refresh token is stored, the client refreshes **once**
and retries. Concurrent requests share a single refresh request; if the refresh fails the
store is cleared and the original error is thrown.

| Method | Endpoint |
|---|---|
| `register`, `verifyEmail`, `resendVerification` | `/register`, `/verify-email`, `/resend-verification` |
| `login`, `verify2FALogin`, `refresh`, `logout`, `profile` | `/login`, `/2fa/login-verify`, `/refresh-token`, `/logout`, `/profile` |
| `forgotPassword`, `resetPassword` | `/forgot-password`, `/reset-password` |
| `requestMagicLink`, `verifyMagicLink` | `/magic-link/request`, `/magic-link/verify` |
| `passkeys`, `renamePasskey`, `deletePasskey` | `/passkeys`, `/passkeys/{id}` |
| `generateTotp`, `verifyTotpSetup`, `enableTwoFactor`, `disableTwoFactor` | `/2fa/...` |
| `generateRecoveryCodes`, `enableEmail2FA`, `enableSMS2FA`, `enableBackupEmail2FA`, `disableBackupEmail2FA` | `/2fa/...` |
| `addBackupEmail`, `verifyBackupEmail`, `removeBackupEmail`, `backupEmailStatus` | `/2fa/backup-email...` |
| `addPhone`, `verifyPhone`, `removePhone`, `phoneStatus` | `/phone...` |
| `trustedDevices`, `revokeTrustedDevice`, `revokeAllTrustedDevices` | `/2fa/trusted-devices...` |
| `activityLogs`, `activityLog`, `activityLogEventTypes`, `exportActivityLogs` | `/activity-logs...` |
| `ssoProviders`, `ssoStartUrl`, `exchangeSSO` | `/auth/sso/...` |
| `updateProfile`, `updateEmail`, `updatePassword`, `setPassword`, `deleteAccount` | `/profile...` |
| `socialAccounts`, `unlinkSocialAccount` | `/profile/social-accounts...` |
| `sessions`, `revokeSession`, `revokeAllSessions` | `/sessions` |

## OIDC with PKCE

```ts
import { generatePkce, randomState } from "@gjovanovicst/auth-api-client";

const config = await client.oidcDiscovery();
const pkce = await generatePkce();

const url = client.authorizationUrl(config, {
	clientId: "my-spa",
	redirectUri: window.location.origin + "/callback",
	state: randomState(),
	codeChallenge: pkce.challenge,
});
window.location.assign(url);

// on /callback
const tokens = await client.exchangeCode(config, {
	code: new URL(location.href).searchParams.get("code")!,
	redirectUri: window.location.origin + "/callback",
	clientId: "my-spa",
	codeVerifier: sessionStorage.getItem("pkce")!,
});
const claims = await client.userinfo(config, tokens.access_token);
const keys = await client.jwks(config); // cached for five minutes
```

`authorizationUrl` is pure — no request is made. OIDC calls skip `X-App-ID`; the
application is part of the issuer path.

### Verifying the ID token

`verifyIdToken` uses Web Crypto (`RSASSA-PKCS1-v1_5`, SHA-256) and the cached JWKS. An
unknown `kid` triggers one key-set refetch, so a signing-key rotation does not break
tokens issued under the new key:

```ts
import { IdTokenError } from "@gjovanovicst/auth-api-client";

try {
	const claims = await client.verifyIdToken(config, tokens.id_token!, {
		clientId: "my-spa", // required; aud must include it
		nonce: savedNonce, // optional; compared when set
	});
	console.log(claims.sub, claims.email, claims.email_verified);
} catch (error) {
	if (error instanceof IdTokenError) {
		// error.code: "signature" | "issuer" | "audience" | "nonce" |
		//             "expired" | "not_yet_valid" | "malformed" | "key_not_found"
	}
	throw error;
}
```

Checks follow OIDC Core §3.1.3.7: signature, `iss`, `aud`, `nonce` when expected, and
`exp`/`iat`/`nbf` with a 30-second leeway (`leewaySeconds` overrides it). Only RS256 is
accepted. `claims` is typed (`IDTokenClaims`): `sub`, `email`, `email_verified`, `name`,
`nonce`, `auth_time` plus indexed access to any other claim.

## Activity logs

```ts
const page = await client.activityLogs({
	page: 1,
	limit: 20,
	eventType: "LOGIN",
	startDate: "2026-01-01",
	endDate: "2026-01-31",
});
const log = await client.activityLog(page.data[0].id);
const types = await client.activityLogEventTypes();

const json = await client.exportActivityLogs({ eventType: "LOGIN" });
// json.json has data/count/truncated/exported_at
const csv = await client.exportActivityLogs({ format: "csv" });
// csv.csv is raw UTF-8 CSV; csv.truncated comes from X-Export-Truncated
```

`details` is `unknown` because it differs by event type. JSON export also carries
`truncated` in the body; CSV callers should read `result.truncated`. Dates are `YYYY-MM-DD`
and out-of-range pagination/filter values are rejected by the API.

## 2FA, phone and trusted devices

```ts
await client.disableTwoFactor(current2FACode); // code is required
const codes = await client.generateRecoveryCodes(current2FACode);
const emailCodes = await client.enableEmail2FA();
const smsCodes = await client.enableSMS2FA(); // phone must be verified first

await client.addBackupEmail("backup@example.com");
await client.verifyBackupEmail(tokenFromEmail);
const backup = await client.backupEmailStatus();

await client.addPhone("+12125551234");
await client.verifyPhone("123456");
const phone = await client.phoneStatus();

const devices = await client.trustedDevices();
await client.revokeTrustedDevice(devices[0].id);
await client.revokeAllTrustedDevices();
```

The overloaded `disableTwoFactor` keeps the legacy options-only call compiling, but a
verification code is required and the call rejects without one. `verifyBackupEmail` is the
public verification-link endpoint and does not send a bearer token. Recovery codes are
returned once by the enabling methods; do not log them.

## Self-service profile, social accounts and sessions

```ts
const user = await client.updateProfile({ name: "New Name", locale: "en-US" });
await client.updateEmail("new@example.com", currentPassword);
await client.updatePassword(currentPassword, newPassword);
await client.setPassword(initialPassword); // social-only accounts, 409 if already set

const accounts = await client.socialAccounts();
await client.unlinkSocialAccount(accounts[0].id);
const sessions = await client.sessions();
await client.revokeSession(sessions[1].id); // not the current session
await client.revokeAllSessions();            // keeps the current session
```

`deleteAccount(password)` sends `confirm_deletion: true` and clears local token storage
only after the API confirms deletion. Use `logout()` for the current session; the session
revoke endpoint rejects revoking the current session.

## Enterprise SSO

Enterprise SSO is a browser flow. Discover the providers and redirect the browser to the
start URL; the API sets the state-binding cookie on that navigation.

```ts
const providers = await client.ssoProviders();
const startUrl = client.ssoStartUrl(providers.providers[0].id, window.location.origin + "/sso/callback");
window.location.assign(startUrl);
```

When the IdP returns to the frontend with a one-time `sso_code`, exchange it. This helper
uses `credentials: "include"` so the browser state cookie is sent:

```ts
const tokens = await client.exchangeSSO(new URL(location.href).searchParams.get("sso_code")!);
```

Never log the exchange code or state cookie. `ssoProviders` returns only the public
provider shape (id/name/kind) and the app's `sso_required` policy.

## Webhook signatures

Deliveries carry `X-Webhook-Signature: sha256=<hex>` over the raw body. Use the Web
Crypto helper before JSON parsing:

```ts
import { verifyWebhookSignature } from "@gjovanovicst/auth-api-client";

const raw = new Uint8Array(await request.arrayBuffer());
const signature = request.headers.get("x-webhook-signature") ?? "";
if (!(await verifyWebhookSignature(endpointSecret, raw, signature))) {
	return new Response("invalid signature", { status: 401 });
}
```

`signWebhookPayload` produces the same format for tests and simulators. The helper accepts
a string or `Uint8Array`, and uses case-insensitive hex matching.

## Browser helpers: social start and passkeys

Social login starts with a browser navigation. The SDK builds the URL with `app_id` in the
query (browser navigation cannot set `X-App-ID`) and optional `redirect_uri`:

```ts
window.location.assign(client.socialLoginUrl("google", window.location.origin + "/callback"));
```

Passkey ceremonies use `navigator.credentials` and never expose private keys to the SDK.
The SDK converts the server's base64url JSON to `ArrayBuffer` inputs and serializes the
browser credential back to the API's JSON shape:

```ts
// Discoverable/passwordless login
await client.passkeyLogin();

// Register a passkey for the authenticated user
await client.passkeyRegister("Laptop");

// Complete a passkey 2FA login challenge
const tokens = await client.passkey2FALogin(tempToken);
```

The second argument of each passkey ceremony method can be a custom `WebAuthnLike`
(`get`/`create`) for tests or a non-browser adapter; in a browser the default is
`navigator.credentials`. Passkey management (`passkeys`, `renamePasskey`, `deletePasskey`)
is a plain authenticated API surface available in all SDKs; only the WebAuthn ceremonies
are browser-only. The magic-link API is email request/verify and exposes no non-secret
redirect URL, so there is no magic-link URL helper. Admin credentials must never be bundled
with these browser helpers.

## Errors, retries, timeouts

Non-2xx responses throw `ApiError` with `status`, `message`, `requestId` and `body`;
`ApiError.isStatus(err, 409)` is the shorthand. Idempotent `GET`s are retried twice on
`429`/`5xx` (honouring `Retry-After`); writes are never retried. `timeoutMs` defaults to
30 s and is combined with your `signal`.

```ts
try {
	await client.register(email, password);
} catch (error) {
	if (ApiError.isStatus(error, 409)) {
		// already registered
	}
}
```

## Schema types

`npm run types:generate` turns `docs/swagger.json` into interfaces under the
`@gjovanovicst/auth-api-client/schemas` subpath; CI fails when the file is stale.

```ts
import type { LoginRequest, UserResponse } from "@gjovanovicst/auth-api-client/schemas";
```

## Example and tests

The vanilla example runs against a local stack with no bundler:

```bash
make docker-dev
cd sdk/ts && npm run build && python -m http.server 8081
# open http://localhost:8081/examples/vanilla/
```

`npm test` runs 40 tests with the built-in `node:test` runner against stubbed `fetch`
calls — token storage, the 2FA challenge, refresh-on-401 and the single-flight refresh,
logout, retry policy, error mapping, abort handling, OIDC helpers, enterprise SSO helpers,
profile/social/session flows, 2FA/phone/trusted-device flows, activity-log/export flows,
mocked WebAuthn/social browser helpers and webhook signatures. CI runs `types:check`,
`typecheck`, `build` and `test` in the `TypeScript SDK` job (`make ts-check` locally after
`npm ci`).

The live contract suite shares a generated fixture with the Go and Python SDKs. Start the API and its
PostgreSQL/Redis stack, then run `make contract-fixture && make sdk-contract`; the fixture
and shared scenarios are documented in
[sdk/contract/README.md](https://github.com/gjovanovicst/golang-auth-api/tree/main/sdk/contract).
The TypeScript contract test is separate from `npm test` (`npm run test:contract` after
`npm run build` and the fixture), and `make sdk-parity` checks the shared method manifest.
