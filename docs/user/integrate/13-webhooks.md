# Webhooks

Webhooks push authentication events to your systems: a Slack alert on a new social link, a
CRM sync on registration, an audit sink for password changes.

## Events

| Event | Fires when |
|---|---|
| `user.registered` | A user registers (before or after email verification, depending on the app) |
| `user.verified` | The email address is verified |
| `user.login` | A successful login (including after 2FA) |
| `user.password_changed` | The password is changed by the user |
| `user.password_set` | A password is set on a social-only account |
| `2fa.enabled` / `2fa.disabled` | A second factor is enabled or disabled |
| `2fa.sms_recovery.sent` | An SMS recovery code was requested during login |
| `social.linked` / `social.unlinked` | A social account is attached or removed |

## Managing endpoints

Via the admin API (global, `X-Admin-API-Key`) or the app API (scoped, `X-App-ID` +
`X-App-API-Key`):

| Action | Admin | App-scoped |
|---|---|---|
| List | `GET /admin/webhooks` | `GET /app/:id/webhooks` |
| Create | `POST /admin/webhooks/apps/:app_id` | `POST /app/:id/webhooks` |
| Toggle | `PUT /admin/webhooks/:id/toggle` | `PUT /app/:id/webhooks/:webhook_id/toggle` |
| Delete | `DELETE /admin/webhooks/:id` | `DELETE /app/:id/webhooks/:webhook_id` |
| Deliveries | `GET /admin/webhooks/:id/deliveries` | `GET /app/:id/webhooks/:endpoint_id/deliveries` |
| Redeliver one attempt | `POST /admin/webhooks/deliveries/:id/redeliver` | — |
| Retry all failed | `POST /admin/webhooks/:id/redeliver-failed` | — |
| Rotate secret | `POST /admin/webhooks/:id/rotate` | — |

The same endpoints exist in the admin GUI under *Webhooks*.

## Destination security

Webhook URLs must be public `http`/`https` destinations. The API rejects embedded credentials,
`localhost`, literal loopback/private/link-local/CGNAT/metadata addresses and non-HTTP
schemes at registration, and validates again immediately before every delivery. DNS is
resolved at dial time and every resolved IP is checked before connecting; webhook redirects
are refused and proxy environment variables are ignored for webhook delivery. Existing
stored endpoints are revalidated on delivery and dead-lettered if they target a blocked
destination.

For self-hosted deployments that need an internal receiver, set
`WEBHOOK_ALLOW_PRIVATE_HOSTS` to a comma-separated list of **exact** trusted hosts or
`host:port` entries (for example `internal-webhook:8080,127.0.0.1:9000`). Wildcards and CIDRs
are not accepted. Keep this empty on internet-facing deployments, and never allowlist cloud
metadata/link-local endpoints. Only issues and rotates these URLs from trusted admin/app
credentials; `webhooks:write`/`webhooks:read` app keys are sensitive.

## Secret storage and rotation

Signing secrets are stored encrypted: the database holds AES-256-GCM ciphertext in
`secret_enc` plus a `secret_key_version`, never the plaintext. The plaintext is
returned exactly once — by `POST /admin/webhooks/apps/:app_id` on creation and by
`POST /admin/webhooks/:id/rotate` on rotation — and cannot be read back afterwards.

Encryption needs `WEBHOOK_SECRET_ENCRYPTION_KEY` (base64-encoded 32 bytes). If the
variable is missing while rows already store ciphertext, the API refuses to start
instead of silently delivering unsigned payloads. Legacy plaintext rows are encrypted
on startup, so upgrading needs no manual data migration:

```bash
# generate a key once, store it in your secret manager
openssl rand -base64 32
```

Rotate an endpoint's secret when it leaks or on a schedule. The receiver must accept
the new value before the next delivery, so rotate during a deploy where both secrets
are accepted, then drop the old one.

The encryption key that protects those secrets at rest can be rotated separately, without
handing out new `whsec_…` values: the service loads the current key plus an optional
previous one, and `make reencrypt-webhooks` rewrites the stored ciphertext. The procedure
is in the [operations runbook](../deploy/26-runbook.md).

## Delivery format

Each delivery is a `POST` with a JSON body and three headers:

```
Content-Type: application/json
X-Webhook-Event: user.registered
X-Webhook-App-ID: 00000000-0000-0000-0000-000000000001
X-Webhook-Signature: sha256=<hex>
```

The signature is an HMAC-SHA256 of the raw request body using the endpoint's secret:

```js
const expected = "sha256=" + crypto
  .createHmac("sha256", endpointSecret)
  .update(rawBody)
  .digest("hex");

if (!crypto.timingSafeEqual(Buffer.from(expected), Buffer.from(header))) {
  return res.status(401).end();
}
```

Always compare in constant time and compute the HMAC over the **raw** body, before JSON
parsing.

## Retries

A delivery that returns a non-2xx status or fails to connect is retried according to the
endpoint's policy. Each attempt is stored with its status code, response body, latency and
the next retry time; inspect them in the GUI (*Webhooks → Deliveries*) or through the
deliveries endpoint above.

| Field | Range | Default | Meaning |
|---|---|---|---|
| `max_attempts` | 1–10 | `5` | Total deliveries, including the first |
| `request_timeout_seconds` | 1–60 | `10` | Per-attempt HTTP timeout |
| `backoff` | `exponential`, `linear`, `fixed` | `exponential` | How the pause grows |
| `retry_disabled` | `true`/`false` | `false` | Send once and stop |

Delays: *exponential* waits `2^attempt` seconds (2 s, 4 s, 8 s, … capped at one hour),
*linear* waits 30 s × attempt, *fixed* always waits 60 s. The defaults reproduce the
behaviour every endpoint had before policies existed, so existing registrations keep
working unchanged.

When the attempt budget is spent — or retries are disabled — the last delivery is marked
`dead_letter: true` and no further attempt is scheduled. A dead letter is a normal
outcome, not an error: the receiver never accepted the payload. Endpoints can be disabled
without deleting their history.

## Filtering the delivery log and redelivering

The deliveries endpoints accept the same filters the GUI offers, and they survive
pagination:

| Parameter | Values | Meaning |
|---|---|---|
| `status` | `success`, `pending`, `failed`, `dead_letter` | Mutually exclusive outcome of the attempt |
| `event_type` | e.g. `user.registered` | Narrows an app-wide list to one event |
| `q` | free text | Case-insensitive search inside the response body |
| `from`, `to` | `YYYY-MM-DD` or RFC 3339 | Creation time range; a bare `to` date covers the whole day |

`pending` means a retry is still scheduled; `failed` means the attempt will not run
again (dead letter, or no retry was ever scheduled).

After fixing a receiver, replay the stored payload instead of waiting for the next real
event:

```bash
# one attempt (also available per row in the GUI)
curl -X POST -H "X-Admin-API-Key: $ADMIN_API_KEY" \
  http://localhost:8080/admin/webhooks/deliveries/<delivery-id>/redeliver

# every event of an endpoint whose last attempt failed permanently
curl -X POST -H "X-Admin-API-Key: $ADMIN_API_KEY" \
  http://localhost:8080/admin/webhooks/<endpoint-id>/redeliver-failed
```

A redelivery creates a **new** delivery row with a fresh retry budget (attempt #1) and
leaves the original attempt untouched, so the history stays auditable. Attempts of the
same event share a payload, so *retry all failed* replays the newest failure of each
payload once, up to 50 events per call. Both actions write a `WEBHOOK_REDELIVERED`
entry to the activity log with the endpoint, both delivery IDs and the acting admin
(user or `admin-api-key`).


## Choosing between webhooks and polling

- **Webhooks** — react to an event in near real time. Treat them as at-least-once: make
  the handler idempotent using the event type plus a stable identifier from the payload.
- **Polling** — `GET /admin/activity-logs` (or the per-user logs endpoint) is the durable
  record; use it for reconciliation when a webhook was missed.
