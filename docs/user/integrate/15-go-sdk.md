# Go SDK

Compatibility and per-tier coverage: [SDK parity and compatibility](18-sdk-compatibility.md).
The separate backend-only admin client is documented in [Go admin client](19-admin-go-sdk.md).

A dependency-free client for the public API. It lives in its own module so importing it
does not drag the server's dependencies (Gin, GORM, Redis) into your build graph.

```bash
go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.2.0
```

Go module tags use the nested-module form `sdk/go/vX.Y.Z`; pin a released version with
`@vX.Y.Z` (the current source version is 0.2.0, targeting server API v2.4.0).

```go
client, err := authapi.New("https://auth.example.com", "00000000-0000-0000-0000-000000000001",
	authapi.WithTimeout(15*time.Second))
```

Every call takes a `context.Context`; every request carries `X-App-ID`. The client is safe
for concurrent use after construction.

## Log in and use the tokens

```go
result, err := client.Login(ctx, "user@example.com", "Str0ng!Passw0rd")
switch {
case authapi.IsStatus(err, 403):
	// the address is not verified yet
case err != nil:
	return err
case result.Challenge != nil:
	// the account has 2FA: ask for a code, then
	// tokens, err := client.Verify2FALogin(ctx, result.Challenge.TempToken, code)
default:
	// tokens are already stored in the client
	user, err := client.Profile(ctx)
}
```

Tokens live in a `TokenStore`; the default is in-memory. Supply your own to persist them:

```go
type keyringStore struct{ /* ... */ }

func (s keyringStore) Load() (authapi.Tokens, bool) { /* ... */ }
func (s keyringStore) Save(authapi.Tokens)          { /* ... */ }
func (s keyringStore) Clear()                       { /* ... */ }

client, _ := authapi.New(baseURL, appID, authapi.WithTokenStore(keyringStore{}))
```

When a request answers `401` and a refresh token is stored, the client refreshes once and
retries; concurrent callers share that single refresh. `client.Refresh(ctx)` forces a
rotation, `client.Logout(ctx)` revokes the session and clears the store.

| Method | Endpoint |
|---|---|
| `Register`, `VerifyEmail`, `ResendVerification` | `/register`, `/verify-email`, `/resend-verification` |
| `Login`, `Refresh`, `Logout`, `Profile` | `/login`, `/refresh-token`, `/logout`, `/profile` |
| `ForgotPassword`, `ResetPassword` | `/forgot-password`, `/reset-password` |
| `RequestMagicLink`, `VerifyMagicLink` | `/magic-link/request`, `/magic-link/verify` |
| `Passkeys`, `RenamePasskey`, `DeletePasskey` | `/passkeys`, `/passkeys/{id}` |
| `GenerateTOTP`, `VerifyTOTPSetup`, `Enable2FA`, `Disable2FA`, `Verify2FALogin` | `/2fa/...` |
| `GenerateRecoveryCodes`, `EnableEmail2FA`, `EnableSMS2FA`, `EnableBackupEmail2FA`, `DisableBackupEmail2FA` | `/2fa/...` |
| `AddBackupEmail`, `VerifyBackupEmail`, `RemoveBackupEmail`, `BackupEmailStatus` | `/2fa/backup-email...` |
| `AddPhone`, `VerifyPhone`, `RemovePhone`, `PhoneStatus` | `/phone...` |
| `TrustedDevices`, `RevokeTrustedDevice`, `RevokeAllTrustedDevices` | `/2fa/trusted-devices...` |
| `ActivityLogs`, `ActivityLog`, `ActivityLogEventTypes`, `ExportActivityLogs` | `/activity-logs...` |
| `SSOProviders`, `SSOStartURL`, `ExchangeSSO` / `ExchangeSSOWithCookie` | `/auth/sso/...` |
| `UpdateProfile`, `UpdateEmail`, `UpdatePassword`, `SetPassword`, `DeleteAccount` | `/profile...` |
| `SocialAccounts`, `UnlinkSocialAccount` | `/profile/social-accounts...` |
| `Sessions`, `RevokeSession`, `RevokeAllSessions` | `/sessions` |

## TOTP enrolment

```go
setup, err := client.GenerateTOTP(ctx)          // render setup.QRCodeURL as a QR code
err = client.VerifyTOTPSetup(ctx, code)         // prove the authenticator works
codes, err := client.Enable2FA(ctx)             // show the recovery codes once
```

## OIDC relying party

```go
config, err := client.OIDCDiscovery(ctx)
pkce, err := authapi.GeneratePKCE()
state, err := authapi.RandomState()

url, err := client.AuthorizationURL(config, authapi.AuthorizationRequest{
	ClientID:      "my-client",
	RedirectURI:   "https://app.example.com/callback",
	State:         state,
	Nonce:         "nonce",
	CodeChallenge: pkce.Challenge,
})
// redirect the browser to url; on the callback:
tokens, err := client.ExchangeCode(ctx, config, code, redirectURI, pkce.Verifier, "my-client", "")
claims, err := client.UserInfo(ctx, config, tokens.AccessToken)
key, err := client.SigningKey(ctx, config, kid) // cached JWKS, *rsa.PublicKey
```

Discovery, token, userinfo and JWKS calls skip `X-App-ID` (the application is in the
path). The key set is cached for five minutes per `jwks_uri`.

### Verifying the ID token

`VerifyIDToken` fetches the JWKS, verifies the RS256 signature with the key named by the
token's `kid` — refetching the key set once when the `kid` is unknown, which is what a
signing-key rotation looks like to a relying party — and then checks `iss`, `aud`,
`nonce` and `exp`/`iat` (30-second leeway by default):

```go
idClaims, err := client.VerifyIDToken(ctx, config, tokens.IDToken, authapi.VerifyOptions{
	ClientID: "my-client", // required; the id_token aud must include it
	Nonce:    nonce,       // optional; compared when non-empty
})
switch {
case errors.Is(err, authapi.ErrIDTokenSignature),
	errors.Is(err, authapi.ErrIDTokenIssuer),
	errors.Is(err, authapi.ErrIDTokenAudience),
	errors.Is(err, authapi.ErrIDTokenNonce),
	errors.Is(err, authapi.ErrIDTokenExpired),
	errors.Is(err, authapi.ErrIDTokenNotYetValid),
	errors.Is(err, authapi.ErrIDTokenMalformed),
	errors.Is(err, authapi.ErrIDTokenKeyNotFound):
	// reject the login — the sentinel says why
case err != nil:
	// the JWKS could not be fetched
}

log.Printf("signed in as %s (%s)", idClaims.Email, idClaims.Subject)
```

The returned `IDTokenClaims` carry `sub`, `email`, `email_verified`, `name`, `nonce`,
`auth_time`, and the standard `iss`/`aud`/`exp`/`iat`. Only `RS256` is accepted; any other
`alg` is rejected as malformed. `VerifyOptions.Leeway` overrides the 30-second clock-skew
allowance.

## Activity logs

```go
page, err := client.ActivityLogs(ctx, authapi.ActivityLogQuery{
	Page: 1, Limit: 20, EventType: "LOGIN",
	StartDate: "2026-01-01", EndDate: "2026-01-31",
})
log, err := client.ActivityLog(ctx, page.Data[0].ID)
types, err := client.ActivityLogEventTypes(ctx)

exported, err := client.ExportActivityLogs(ctx, authapi.ActivityLogExportQuery{Format: "json", EventType: "LOGIN"})
// exported.JSON has Data/Count/Truncated/ExportedAt
csv, err := client.ExportActivityLogs(ctx, authapi.ActivityLogExportQuery{Format: "csv"})
// csv.CSV is the raw UTF-8 CSV (the API includes a BOM); csv.Truncated comes from X-Export-Truncated
```

`Details` is intentionally `any`/untyped because event details differ by event type. Export
JSON also exposes `Truncated` in the body; CSV callers should read `Truncated`. Dates are
`YYYY-MM-DD` and the API returns 400 for out-of-range pagination/filter values.

## 2FA, phone and trusted devices

```go
err := client.Disable2FA(ctx, current2FACode) // code is required
codes, err := client.GenerateRecoveryCodes(ctx, current2FACode)
emailCodes, err := client.EnableEmail2FA(ctx)
smsCodes, err := client.EnableSMS2FA(ctx) // phone must be verified first

err = client.AddBackupEmail(ctx, "backup@example.com")
err = client.VerifyBackupEmail(ctx, tokenFromEmail)
status, err := client.BackupEmailStatus(ctx)

err = client.AddPhone(ctx, "+12125551234")
err = client.VerifyPhone(ctx, "123456")
phone, err := client.PhoneStatus(ctx)

devices, err := client.TrustedDevices(ctx)
err = client.RevokeTrustedDevice(ctx, devices[0].ID)
err = client.RevokeAllTrustedDevices(ctx)
```

`Disable2FA` accepts a variadic code so existing callers still compile, but the API
requires the code; calling it without one fails before sending a request. `VerifyBackupEmail`
is the public verification-link endpoint and deliberately does not send a bearer token.
Recovery codes are returned once by the enabling methods; do not log them.

## Self-service profile, social accounts and sessions

```go
user, err := client.UpdateProfile(ctx, authapi.ProfileUpdate{Name: "New Name", Locale: "en-US"})
err = client.UpdateEmail(ctx, "new@example.com", currentPassword)
err = client.UpdatePassword(ctx, currentPassword, newPassword)
err = client.SetPassword(ctx, initialPassword) // social-only accounts, 409 if already set

accounts, err := client.SocialAccounts(ctx)
err = client.UnlinkSocialAccount(ctx, accounts[0].ID)
sessions, err := client.Sessions(ctx)
err = client.RevokeSession(ctx, sessions[1].ID) // not the current session
err = client.RevokeAllSessions(ctx)             // keeps the current session
```

`DeleteAccount` sends `confirm_deletion: true`, requires the current password for
password-based accounts, and clears the client's stored tokens only after the API
confirms deletion. `Client.Refresh`/`Logout` remain the token lifecycle methods; use
`Logout` to revoke the current session.

## Enterprise SSO

The enterprise federation login is a browser flow. The SDK discovers enabled providers and
can build the start URL; the browser must visit that URL so the API can set its
state-binding cookie and redirect to the organisation IdP.

```go
providers, err := client.SSOProviders(ctx)
startURL, err := client.SSOStartURL(providers.Providers[0].ID, "https://app.example.com/sso/callback")
// redirect the browser to startURL
```

After the IdP redirects back to the frontend with a one-time `sso_code`, exchange it for
normal tokens. The exchange is bound to the browser that started the login. Either keep
the browser cookie in a configured `http.CookieJar` and call `ExchangeSSO`, or forward the
browser's cookie header explicitly from a BFF:

```go
tokens, err := client.ExchangeSSOWithCookie(ctx, ssoCode, browserCookieHeader)
```

Never log the state cookie or the exchange code. Discovery and start URL construction do
not expose issuer, client secret or provider certificates.

## Webhook signatures

Webhook deliveries carry `X-Webhook-Signature: sha256=<hex>` over the raw request body.
Verify it before JSON parsing:

```go
body, _ := io.ReadAll(r.Body)
if !authapi.VerifyWebhookSignature(endpointSecret, body, r.Header.Get(authapi.WebhookSignatureHeader)) {
	http.Error(w, "invalid signature", http.StatusUnauthorized)
	return
}
```

`SignWebhookPayload` produces the same format for tests and simulators. Always use the
raw body; re-marshalling JSON changes the signature.

## Browser-only flows

WebAuthn/passkey login and registration ceremonies, WebAuthn 2FA and social-login start
navigation require a browser and `navigator.credentials`/cookie handling. The Go SDK does
not create or collect browser credentials or private keys; use the TypeScript browser
helpers for those flows and call the Go SDK for server-side API work. Admin keys must not
be shipped to browser code.

## Errors and retries

Every non-2xx response is an `*authapi.APIError` with `StatusCode`, `Message`, `RequestID`
and `RawBody`; `authapi.IsStatus(err, http.StatusConflict)` is the shorthand.

The client retries idempotent `GET` requests on `429` and `5xx` (twice, honouring
`Retry-After`). Writes are never retried: registering twice or replaying a rotation is
worse than surfacing the error.

## Example

[`sdk/go/examples/basic`](https://github.com/gjovanovicst/golang-auth-api/tree/main/sdk/go/examples/basic)
runs the whole flow against a local stack:

```bash
make docker-dev
cd sdk/go && go run ./examples/basic
```

The module is tested in CI (`Go SDK` job): `go test ./...` covers token storage, the
2FA challenge, refresh-on-401, retry policy, error mapping, OIDC helpers, enterprise SSO
helpers and webhook signatures with `httptest` servers.

The live contract suite shares a generated fixture with the TypeScript and Python SDKs. Start the API
and its PostgreSQL/Redis stack, then run `make contract-fixture && make sdk-contract`; the
fixture and shared scenarios are documented in
[sdk/contract/README.md](https://github.com/gjovanovicst/golang-auth-api/tree/main/sdk/contract).
The CI `SDK Contract` job runs the same commands, and `make sdk-parity` checks the shared
Go/TS method manifest.
