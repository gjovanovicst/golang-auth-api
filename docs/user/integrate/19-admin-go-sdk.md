# Go admin client (backend-only)

`github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin` is the backend-only Go client
for the Auth API admin surface. It is a separate package in the existing Go SDK module and
is released with `sdk/go/v0.2.0`.

**Never ship this client or an admin API key to browser code.** Admin/SCIM credentials
must stay on the server; the public TypeScript/Python SDKs and `authapi` deliberately do
not accept them. The SCIM 2.0 provisioning client is documented separately in
[Go SCIM client](20-scim-go-client.md).

```bash
go get github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin@v0.2.0
```

```go
client, err := authadmin.New(
    "https://auth.example.com",
    os.Getenv("AUTH_ADMIN_API_KEY"),
    authadmin.WithTimeout(15*time.Second),
)
if err != nil {
    return err
}

org, err := client.CreateOrganization(ctx, authadmin.CreateOrganizationRequest{
    Name: "Acme",
    Description: "Main organisation",
})
if err != nil {
    return err
}

// Scope the next calls to one organisation.
scoped := client.WithOrganization(org.ID)
team, err := scoped.CreateTeam(ctx, authadmin.CreateTeamRequest{Name: "Platform"})
```

Every call takes a `context.Context`. The client sends `X-Admin-API-Key` and an optional
`X-Organization-ID`; keys may be static or DB-backed server keys. `WithOrganization`
returns a shallow copy scoped to one call sequence and leaves the original client
unchanged. Requests are never automatically retried, including mutations.

## Initial method surface

| Area | Methods |
|---|---|
| Organisations | `CreateOrganization`, `ListOrganizations`, `GetOrganization`, `UpdateOrganization`, `DeleteOrganization` |
| Organisation admins | `ListOrganizationAdmins`, `CreateOrganizationAdmin`, `UpdateOrganizationAdmin`, `DeleteOrganizationAdmin` |
| Teams | `ListTeams`, `CreateTeam`, `GetTeam`, `UpdateTeam`, `DeleteTeam` |
| Team members/roles | `ListTeamMembers`, `AddTeamMember`, `RemoveTeamMember`, `ListTeamRoles`, `AssignTeamRole`, `RemoveTeamRole` |
| Users | `ExportUsers`, `ImportUsers`, `ListUserMemberships`, `AddUserMembership`, `RemoveUserMembership`, `ListUserTrustedDevices`, `RevokeUserTrustedDevice`, `RevokeAllUserTrustedDevices` |
| SCIM tokens | `ListSCIMTokens`, `CreateSCIMToken`, `RotateSCIMToken`, `RevokeSCIMToken` |
| Webhooks | `ListWebhookEndpoints`, `CreateWebhookEndpoint`, `ListWebhookEndpointsByApp`, `ToggleWebhookEndpoint`, `DeleteWebhookEndpoint`, `RotateWebhookEndpointSecret`, `ListWebhookDeliveriesByEndpoint`, `ListWebhookDeliveriesByApp`, `RedeliverWebhookDelivery`, `RedeliverFailedWebhookDeliveries` |

List methods accept `ListOptions` (`Page`, `PageSize`, and optionally `Search`). Team and
organisation-role mutations require the appropriate organisation header/key on the
server; use `WithOrganization` or configure `WithOrganizationID` once.

### User import/export

`ExportUsers` returns a decoded JSON export (`Data`, `Count`, `Truncated`, `ExportedAt`)
or raw CSV (`CSV` plus `Truncated`). `ImportUsers` uploads a CSV or JSON file as multipart
`file` for an application; duplicate emails are skipped and reported by the server. Both
methods require the application ID and honour the active organisation scope.

### Webhook and SCIM secrets

`CreateWebhookEndpoint`, `RotateWebhookEndpointSecret`, `CreateSCIMToken` and
`RotateSCIMToken` return plaintext secrets because the API returns them only once. The
client returns them directly and never logs or caches them. Store them in your secret
manager; do not put them in application logs, metrics, traces or committed configuration.

## Errors and tests

Non-2xx responses return `*authadmin.APIError` with `StatusCode`, `Message`, `RequestID`
and `RawBody`; `authadmin.IsStatus(err, http.StatusNotFound)` is the shorthand. The error
value retains no request headers, and if a proxy or server echoes the admin key in an error
body the client replaces it with `[REDACTED]` in both the message and raw body.

The package has unit tests for request paths/headers/query/body and response decoding, a
route-inventory test that checks every used path against `cmd/api/main.go`, and a live
contract test that creates and deletes a disposable organisation (including a team and
SCIM token). The live test reads `BASE_URL` and the test-only `ADMIN_API_KEY`; it never
uses a production key. The `SDK Contract` CI job runs it after the shared public contract
fixture.
