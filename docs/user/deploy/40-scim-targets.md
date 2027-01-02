# Outbound SCIM targets

**Status:** in development for v2.7. Targets can be configured and tested. Sending users and
teams follows in [#240](https://github.com/gjovanovicst/golang-auth-api/issues/240); until then an
enabled target does not send anything.

A SCIM target is an external application that receives users and teams of one organisation over
SCIM 2.0. This is the opposite direction of [SCIM provisioning](26-scim.md), where your identity
provider sends users to Auth API.

## Before you start

- Set `WEBHOOK_SECRET_ENCRYPTION_KEY`. It encrypts the credential of every target.
- Apply migration `20261244`.
- Get the SCIM base URL and a bearer token from the external application.

## Add a target in the admin GUI

Organisation owners and super-admins can manage targets. Saving and deleting need a recent
[step-up confirmation](39-admin-step-up.md).

1. Open **SCIM Provisioning** and choose the **Targets (send users)** tab.
2. Select **Add target** and enter the name, base URL and token.
3. Choose which users to send: users with access to one application, or all users of the organisation.
4. Optionally choose the teams to send as groups.
5. Save, then select **Test connection**.
6. Edit the target and select **Enabled**.

An organisation can have up to 20 targets.

## Add a target with the admin API

```bash
curl -X POST "$BASE/admin/scim-targets" \
  -H "X-Admin-API-Key: $ADMIN_API_KEY" -H "X-Organization-ID: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Helpdesk",
    "base_url": "https://helpdesk.example.com/scim/v2",
    "credential": "<token>",
    "scope": "application",
    "application_id": "<application-id>",
    "team_ids": ["<team-id>"]
  }'
```

| Method and path | Purpose |
|---|---|
| `GET /admin/scim-targets` | List the targets |
| `POST /admin/scim-targets` | Create a target, disabled unless `enabled` is `true` |
| `GET /admin/scim-targets/{id}` | Read one target |
| `PUT /admin/scim-targets/{id}` | Change the fields that are sent |
| `DELETE /admin/scim-targets/{id}` | Remove the target and its credential |
| `POST /admin/scim-targets/{id}/test` | Test the connection |

Every request needs a super-admin API key and `X-Organization-ID`. Use `"scope": "organization"`
without `application_id` to send all users of the organisation.

## Credential

The token is stored encrypted and is never returned or shown. To replace it, save the target with a
new token. Changing the base URL also needs the token again, so that nobody can redirect a stored
token to another server.

`make reencrypt-sso` includes these credentials in an
[encryption key rotation](26-runbook.md#rotating-webhook_secret_encryption_key).

## Allowed addresses

- The base URL must use `https` and a public address. Redirects are not followed.
- The address is checked when you save and again for every connection.
- A target on the host of this Auth API deployment (`PUBLIC_URL`) is refused.

For a trusted internal server, add its exact host or `host:port` to `SCIM_ALLOW_PRIVATE_HOSTS`. These
hosts may also use `http`. The setting is separate from `WEBHOOK_ALLOW_PRIVATE_HOSTS`.

## Test connection

The test reads `ServiceProviderConfig` and looks up a user name that does not exist. It changes nothing
at the server. The result is one of these outcomes; text from the server is not shown or stored.

| Outcome | Meaning |
|---|---|
| `ok` | The server answers and accepts the credential |
| `address_not_allowed` | The address is private or otherwise not allowed |
| `connection_failed` | The server cannot be reached, redirects, or its certificate is not valid |
| `timeout` | No answer within 10 seconds |
| `credential_rejected` | The server answered `401` or `403` |
| `not_found` | There is no SCIM service at the base URL |
| `rate_limited` | The server answered `429` |
| `server_error` | The server answered `5xx` |
| `unexpected_response` | The answer is not SCIM 2.0 |
| `credential_unreadable` | The stored token cannot be decrypted; enter it again |

## Deleting

- Deleting a target does not change accounts at the external server.
- Deleting an application also deletes the targets that send its users.
- Deleting a team removes it from the selection.
