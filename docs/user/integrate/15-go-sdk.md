# Go SDK

A dependency-free client for the public API. It lives in its own module so importing it
does not drag the server's dependencies (Gin, GORM, Redis) into your build graph.

```bash
go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi
```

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
| `GenerateTOTP`, `VerifyTOTPSetup`, `Enable2FA`, `Disable2FA`, `Verify2FALogin` | `/2fa/...` |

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
2FA challenge, refresh-on-401, retry policy, error mapping and the OIDC helpers with
`httptest` servers.
