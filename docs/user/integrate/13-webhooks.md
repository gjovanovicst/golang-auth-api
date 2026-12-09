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
| Deliveries | `GET /admin/webhooks/:id/deliveries` | `GET /app/:id/webhooks/deliveries` |
| Rotate secret | `POST /admin/webhooks/:id/rotate` | — |

The same endpoints exist in the admin GUI under *Webhooks*.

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

## Choosing between webhooks and polling

- **Webhooks** — react to an event in near real time. Treat them as at-least-once: make
  the handler idempotent using the event type plus a stable identifier from the payload.
- **Polling** — `GET /admin/activity-logs` (or the per-user logs endpoint) is the durable
  record; use it for reconciliation when a webhook was missed.
