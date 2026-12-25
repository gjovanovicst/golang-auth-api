# SCIM 2.0 Provisioning

SCIM 2.0 (RFC 7643/7644) lets an identity provider (Okta, Microsoft Entra ID, Keycloak or a
SCIM client extension) provision **organisation users** and **groups (teams)** automatically.
A SCIM bearer token is bound to exactly one organisation; it cannot see or modify another
organisation's users, groups, teams or memberships.

- SCIM base URL: `https://<auth-api-host>/scim/v2`
- Authentication: `Authorization: Bearer <scim-token>`
- No `X-App-ID` header is needed. SCIM users are organisation identities; app access and
  roles continue to be managed by memberships/teams in the admin GUI/API.

## Creating and rotating tokens

Tokens are created, rotated and revoked by an **organisation owner or super-admin** in
**Admin GUI → SCIM Provisioning** (`/gui/scim`), or by a super-admin through the admin API
with `X-Organization-ID`:

```bash
# list (hashes are never returned)
curl -H "X-Admin-API-Key: $ADMIN_API_KEY" -H "X-Organization-ID: $ORG_ID" \
  https://<host>/admin/scim-tokens

# create — the plaintext token is shown only in this response
curl -X POST -H "X-Admin-API-Key: $ADMIN_API_KEY" -H "X-Organization-ID: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d '{"label":"Okta production"}' \
  https://<host>/admin/scim-tokens

# rotate (invalidates the old secret immediately)
curl -X POST -H "X-Admin-API-Key: $ADMIN_API_KEY" -H "X-Organization-ID: $ORG_ID" \
  https://<host>/admin/scim-tokens/<token-id>/rotate

# revoke
curl -X DELETE -H "X-Admin-API-Key: $ADMIN_API_KEY" -H "X-Organization-ID: $ORG_ID" \
  https://<host>/admin/scim-tokens/<token-id>
```

Only a SHA-256 hash is stored in `scim_tokens`; list/read APIs expose the label, a short
prefix, creator, last-used time and revocation time. Rotation keeps the same token record
and immediately invalidates the previous secret. Revoked tokens cannot be rotated; create
a new token instead. Prefer creating a new token and updating the IdP before revoking the
old one when zero-downtime rotation is required.

## Endpoints

| Method | Path | Purpose |
|---|---|---|
| GET | `/scim/v2/ServiceProviderConfig` | Capabilities (patch/filter/sort/etag) |
| GET | `/scim/v2/ResourceTypes` | User and Group resource types |
| GET | `/scim/v2/Schemas` | Supported core User/Group schema subset |
| GET/POST | `/scim/v2/Users` | List/filter (GET) or create a user |
| GET/PUT/PATCH/DELETE | `/scim/v2/Users/{id}` | Read, replace, patch or soft-deprovision |
| GET/POST | `/scim/v2/Groups` | List/filter (GET) or create a team-backed group |
| GET/PUT/PATCH/DELETE | `/scim/v2/Groups/{id}` | Read, replace, patch or delete a group |

All endpoints require a valid SCIM bearer token. Missing/invalid tokens return `401` with a
RFC 7644 error envelope. Resource ids from another organisation return `404`. Errors use
`{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"status":"...","scimType":"...","detail":"..."}`.

## User mapping

| SCIM | Organisation identity |
|---|---|
| `userName` / primary `emails[].value` | `users.email` (trimmed/lowercased, unique per organisation) |
| `name.givenName` / `name.familyName` / `name.formatted` | `first_name` / `last_name` / `name` |
| `displayName` | display name (`name` fallback first+last) |
| `externalId` | `users.scim_external_id` |
| `active` | `users.is_active` |
| `id` | stable organisation user UUID |
| `meta` | resourceType/created/lastModified/location/version (ETag-style) |

- Creating a SCIM user creates the **organisation identity only**; no application
  membership or role is invented. Assign app access through Teams (role grants), the
  Users → Application Access panel, `POST /admin/users/{id}/memberships`, or an explicit
  membership flow.
- Duplicate `userName` in the organisation → `409 uniqueness`.
- `active=false` deactivates the identity, revokes its access/refresh tokens and sessions in
  every application and removes trusted devices. Memberships are **retained**, so
  `active=true` restores login/access.
- `DELETE` soft-deprovisions: deactivate, revoke sessions/trusted devices, remove direct app
  memberships and team memberships, and keep the user row for audit. It does not
  hard-delete the identity; a later `POST /Users` with the same `userName` is a duplicate
  (`409`).
- No password is set by SCIM. A provisioned user can sign in through a configured method
  (or use forgot-password / an admin-set password flow); passwords are never returned.

## Group mapping

| SCIM | Teams |
|---|---|
| `displayName` | `teams.name` (unique per organisation) |
| `externalId` | `teams.scim_external_id` |
| `members[].value` | `team_members.user_id` |
| `id` | stable team UUID |

- SCIM Groups map to organisation teams. `create`/`add`/`remove`/`delete` operations update
  `team_members`; removing a member removes inherited access and revokes/loses that
  member's access tokens for applications where the team has role grants (RBAC cache is
  invalidated). Adding a member does not create direct memberships.
- **Role grants are admin-managed.** Assign application roles to the team in
  **Admin GUI → Teams → role grants** (or the `/admin/teams/{id}/roles` API). SCIM itself
  does not invent role mappings; a group without role grants does not grant application
  access even though its users can be members of the team.
- Deleting a SCIM Group deletes the team, its memberships and its application role grants.
  All affected users' RBAC caches/sessions for those applications are invalidated.
- Group `displayName` collisions return `409 uniqueness`.

## Filters, pagination, sorting

Supported filters are conjunction (`and`) chains of equality/comparison expressions; `or`
is rejected with `400 invalidFilter`.

- **Users:** `userName`, `emails`, `emails.value` (`eq`, `ne`, `co`, `sw`);
  `active` (`eq`, `ne`, case-insensitive true/false); `externalId` (`eq`, `ne`, `co`,
  `sw`); `displayName` / `name.formatted` (`eq`, `ne`, `co`, `sw`); `name.givenName` /
  `name.familyName` (`eq`, `ne`, `co`, `sw`).
- **Groups:** `displayName` and `externalId` (`eq`, `ne`, `co`, `sw`).
- String comparisons on `userName`/group `displayName` are case-insensitive; `co` is a
  substring match and `sw` a prefix match.
- `startIndex` is 1-based (default 1); `count` defaults to 100, max 200 (0 returns only
  `totalResults`). Responses use the RFC ListResponse envelope with `totalResults`,
  `startIndex`, `itemsPerPage`, `Resources`.
- `sortBy` supports `userName`/`emails.value`, `displayName`/`name.formatted`,
  `name.givenName`, `name.familyName`, `active`, `externalId`, `id` for Users, and
  `displayName`, `externalId`, `id` for Groups; `sortOrder` is `ascending` (default) or
  `descending`.

## PATCH support

`PATCH` accepts RFC 7644 `PatchOp` with `add`, `replace` and `remove`.

- Users: `active`, `userName`, `displayName`, `externalId`, `name`, `name.givenName`,
  `name.familyName`, `name.formatted`, `emails` (replace the primary email) and paths
  starting with `emails` (for example `emails.value` or `emails[type eq "work"].value`).
  Empty `path` with an object value is supported for these fields. Removing `userName` or
  `emails` is rejected (`400 invalidPath`).
- Groups: `displayName`, `externalId`, `members` (`add` appends, `replace` sets the full
  list, `remove` removes the given members or clears when no value is supplied) and
  `members[value eq "<user-id>"]` for removing one member. Empty `path` with an object
  value is supported.
- Unknown paths return `400 invalidPath`; malformed values return `400 invalidValue`;
  unsupported operations return `400 invalidSyntax`.
- `meta.version` and `ETag` are emitted for resources, but `If-Match` preconditions are not
  enforced (last-write-wins). This is listed as a limitation below.

## IdP setup

### Okta

1. Create a SCIM 2.0 app integration and open **Provisioning → Integration**.
2. Set **SCIM connector base URL** to `https://<auth-api-host>/scim/v2` and
   **Unique identifier field for users** to `userName`.
3. Set authentication mode to **HTTP Header** with `Authorization: Bearer <scim-token>`
   (the token from the SCIM Provisioning page/API).
4. Enable **Create Users**, **Update User Attributes** and **Deactivate Users**; enable
   **Push Groups** and map groups to SCIM Groups (Teams).
5. Run **Test API Credentials**, assign users/groups, then confirm the import in the
   admin Users/Teams pages. Assign application roles to the mirrored team to grant access.

### Microsoft Entra ID

1. In the enterprise application, open **Provisioning → Automatic** and enter
   **Tenant URL** `https://<auth-api-host>/scim/v2` and **Secret Token** `<scim-token>`.
2. **Test Connection**, then configure attribute mappings: `userName` → `userName`,
   `emails[type eq "work"].value` → `userName`, `name.givenName`/`name.familyName`,
   `active` → `active`, and optionally `externalId`.
3. Enable user provisioning; for group provisioning enable **Provision groups** and map
   `displayName`/`members`.
4. Save/restart provisioning and verify the SCIM audit (`ADMIN_ACTION` activity entries with
   `source=scim` and the token label).

### Keycloak

Keycloak distributions do not all ship an outbound SCIM client. Use a SCIM-capable
extension/broker/client for your Keycloak version and configure:

- Base URL `https://<auth-api-host>/scim/v2`
- Bearer token authentication with a token from the SCIM Provisioning page
- User identifier `userName` (email); map `active`, name attributes and external id as above
- Group push to `/Groups` (team) and member values to user ids

If your extension only supports a subset of filters, use `userName eq "..."` and
`displayName eq "..."`; unsupported expressions return `400 invalidFilter`.

## Audit and limitations

- Provisioning writes `ADMIN_ACTION` activity entries with details `source=scim`, the token
  label as actor, the action and the target ids. Org-scoped log queries see them through
  `activity_logs.organization_id`.
- Supported subset only: no `/Users/.search` or `/Groups/.search`, no bulk endpoint, no
  `or` filters, no SCIM role/entitlement mapping, no password or 2FA provisioning, and no
  enterprise-user extension. `If-Match`/optimistic locking is not enforced.
- SCIM token management is owner/super-admin in the GUI and super-admin in the admin API;
  an org-bound admin key cannot manage SCIM tokens.
- A soft-deleted user keeps their `userName`; creating the same email again returns `409`.
- A SCIM-created identity needs app access from a membership/team; use the Teams page or
  membership API. Group membership alone only grants access once the team has role grants.
- The built-in SCIM user/group tools are intentionally small and RFC-shaped; verify your
  IdP's exact payloads against the supported attribute/filter/PATCH matrix above.
