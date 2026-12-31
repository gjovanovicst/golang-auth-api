# Auth API Go SDK

Dependency-free Go client for the public Auth API.

```bash
go get github.com/gjovanovicst/golang-auth-api/sdk/go/authapi@v0.2.0
```

```go
client, err := authapi.New("https://auth.example.com", "00000000-0000-0000-0000-000000000001")
if err != nil {
    return err
}
result, err := client.Login(ctx, "user@example.com", "Str0ng!Passw0rd")
```

The module targets server API v2.4.0 and covers auth (including magic-link request/verify
and passkey list/rename/delete), OIDC/ID token verification, enterprise SSO,
profile/social/session self-service, 2FA/phone/trusted devices, activity logs and webhook
HMAC helpers. The separate backend-only `sdk/go/authadmin` package covers the admin API
and SCIM token management; `sdk/go/authadmin/scim` provides the SCIM 2.0 Users/Groups
client. Admin keys and SCIM tokens are intentionally out of scope for the public `authapi`
client and must never be shipped to browsers.

See the full guide: [Go SDK](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/user/integrate/15-go-sdk.md).
