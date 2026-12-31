# Go SCIM 2.0 client (backend-only)

`github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin/scim` is the backend-only Go
client for SCIM 2.0 provisioning. It is part of the existing Go SDK module and is released
with `sdk/go/v0.2.0`. The token is organisation-scoped by the server; it never sends an
admin API key.

**Never ship this client or a SCIM bearer token to browser code.** SCIM tokens are
provisioning secrets. Keep them on the server and out of logs, metrics, traces and
committed configuration.

```bash
go get github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin/scim@v0.2.0
```

```go
scimClient, err := scim.New("https://auth.example.com", os.Getenv("AUTH_SCIM_TOKEN"))
if err != nil {
    return err
}

user, err := scimClient.CreateUser(ctx, scim.UserInput{
    UserName:    "user@example.com",
    DisplayName: "Example User",
    Name:        &scim.Name{GivenName: "Example", FamilyName: "User"},
    Emails:      []scim.Email{{Value: "user@example.com", Type: "work", Primary: true}},
})
```

The SCIM token obtained from the admin API decides the organisation; all requests use
`Authorization: Bearer <token>` and the SCIM media type
`application/scim+json; charset=utf-8`. Every call takes a `context.Context`.

## Methods

| Area | Methods |
|---|---|
| Discovery | `ServiceProviderConfig`, `ResourceTypes`, `Schemas` |
| Users | `ListUsers`, `SearchUsers`, `GetUser`, `CreateUser`, `ReplaceUser`, `PatchUser`, `DeleteUser` |
| Groups | `ListGroups`, `SearchGroups`, `GetGroup`, `CreateGroup`, `ReplaceGroup`, `PatchGroup`, `DeleteGroup` |

`ListUsers`/`ListGroups` accept `ListOptions` (`Filter`, `StartIndex`, `Count`, `SortBy`,
`SortOrder`). `SearchUsers`/`SearchGroups` implement the RFC 7644 `POST /.search`
operation with `SearchRequest`; `Count` and `StartIndex` are pointers so an explicit
`count: 0` is preserved. Both return the typed `ListResponse[User]` /
`ListResponse[Group]` envelope (`TotalResults`, `StartIndex`, `ItemsPerPage`, `Resources`).

`CreateUser`/`ReplaceUser`/`PatchUser` and the Group equivalents use typed SCIM payloads;
the client adds the appropriate core schema when omitted. `PatchUser`/`PatchGroup` accept
`[]PatchOperation` and send a `PatchOp` envelope. `ReplaceUser`, `PatchUser`, `DeleteUser`
and the Group equivalents accept `scim.WithIfMatch(etag)` for SCIM optimistic locking
(`If-Match`); ETags are returned in `Meta.Version` on successful reads.

## Bulk deferral

SCIM Bulk is **not implemented** in this client and is not supported by the server. The
server's `ServiceProviderConfig` advertises `bulk.supported: false`; there is no `Bulk`
method on the client. Provisioning callers should perform individual Users/Groups
operations. This deferral is intentional for SDK 0.2.0.

## Errors and tests

Non-2xx responses return `*scim.APIError` with `StatusCode`, `Status`, `SCIMType`, `Detail`
and `RawBody`; `scim.IsStatus(err, http.StatusConflict)` is the shorthand. Error values do
not retain request headers. The bearer token is redacted from error details and raw bodies
if a proxy or server echoes it.

Unit tests cover discovery, request paths/headers/query/payloads, `If-Match`, schema
addition, response decoding and token redaction. A route-inventory test checks every used
path against `cmd/api/main.go`; the live contract test creates a disposable SCIM-enabled
organisation, provisions Users and Groups, exercises list/search/replace/patch, then
cleans them up. The `SDK Contract` CI job runs both contract tests using the repository
test-only `ADMIN_API_KEY`; no hosted IdP or production credentials are required.
