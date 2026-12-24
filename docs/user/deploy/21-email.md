# Email and SMTP

The API sends verification links, password resets, 2FA codes and security notifications.
Without SMTP it still works: messages are printed to the log in development mode.

## How a template is resolved

```
per-application template (email_templates.app_id = this app)
        ↓ not found
global template (email_templates.app_id IS NULL)
        ↓ not found
hard-coded default in internal/email/defaults.go
```

The hard-coded defaults are an immutable safety net. Everything above them is editable in
the admin GUI (*Email Templates*), so a broken custom template never blocks login flows.

## Configuring a sender

1. Open *Admin GUI → Email Servers → New*.
2. Pick the scope: **global** (all applications) or a specific application.
3. Fill in host, port, username, password, from address and TLS mode.
4. Mark it **default** for the scope and **active**.
5. Send a test email from the same page.

Resolution order at send time: the application's default active sender → the application's
first active sender → the global default → the global first active sender. Per-application
senders are the right choice for multi-tenant deployments: each customer uses their own
SMTP identity.

## Template engines

| Engine | Use when |
|---|---|
| `go_template` | Default. Go `text/template` syntax: `{{.VerifyURL}}`, `{{if .UserName}}…{{end}}` |
| `placeholder` | Simple `{{variable}}` replacement, no logic |
| `raw_html` | The body is sent as-is; variables are not expanded |

Templates expose the variables registered for their email type. The editor shows the list
and autocompletes them; the same list is available from
`GET /admin/email-variables`.

## Email types

Types are a registry (`email_types`) that groups templates and declares their variables:

`email_verification`, `password_reset`, `two_fa_code`, `welcome`, `account_deactivated`,
`password_changed`, `magic_link`, `new_device_login`, `suspicious_activity`,
`api_key_expiring_soon`, `backup_email_verification`.

Each type has a default subject and a JSON list of variables (`name`, `description`,
`required`). Unknown variables render empty, so typos are silent — preview before saving.

## Development fallback

With no sender configured, `Send` logs the full message:

```
=== EMAIL (DEVELOPMENT/FALLBACK MODE) ===
To: user@example.com
Subject: Verify Your Email Address
Body (text): …
```

This is intentional: you can complete every flow locally without an SMTP server. The
verification link in the log can be pasted into the browser.

## Suppression list

Addresses that hard-bounced, complained or were blocked by an operator are stored per
application in `email_suppressions`. Every send path checks the list **before** the SMTP
call and skips the message with a log line:

```
[email] suppressed send to bounced@example.com for app 00000000-…
```

Manage it in the GUI (*Email Servers → Suppressed addresses*) or through the admin API:

```bash
# list, optionally filtered
curl -s -H "X-Admin-API-Key: $ADMIN_KEY" \
  "http://localhost:8080/admin/email-suppressions?app_id=$APP&q=example.com" | jq

# suppress an address
curl -sX POST http://localhost:8080/admin/email-suppressions \
  -H "X-Admin-API-Key: $ADMIN_KEY" -H "Content-Type: application/json" \
  -d '{"app_id":"'$APP'","email":"bounced@example.com","reason":"hard_bounce","note":"550 5.1.1"}'

# allow it again
curl -sX DELETE -H "X-Admin-API-Key: $ADMIN_KEY" \
  "http://localhost:8080/admin/email-suppressions/$ID"
```

| Reason | Duration | Use |
|---|---|---|
| `hard_bounce` | permanent | mailbox does not exist |
| `complaint` | permanent | the recipient marked the mail as spam |
| `manual` | permanent | operator decision |
| `soft_bounce` | optional `expires_at` | mailbox full / temporary failure |

**Decision record (ingestion).** The store, the enforcement and the manual admin surface
ship in v1.1. v1.2 adds automatic ingestion for the three hosted providers (SES via SNS,
SendGrid Event Webhook, Postmark), each with its own authentication model and payload
verification, behind one adapter interface; v1.3 adds the SMTP DSN/ARF mailbox reader for
self-hosted mail (IMAP or Maildir), reusing the same classification and suppression path.
The classification rules (soft-bounce threshold, window, expiry) are per-application
settings.

### Automatic ingestion

Configure the provider credentials per application in **Applications → Edit → Email
Bounce Ingestion** and point the provider's webhook at:

```
POST https://<api>/webhooks/email/{ses|sendgrid|postmark}/{app_id}
```

The endpoint carries the application in the path and needs no `X-App-ID`; the provider's
signature or credentials are the authentication. A request that fails verification answers
`401`, a malformed payload `400`, an unknown provider `404`. A successful request returns a
summary (`received`, `recorded`, `suppressed`, `below_threshold`, `dropped`, `duplicates`,
`already_suppressed`, `invalid`).

| Provider event | Classified as | Action |
|---|---|---|
| SES `Bounce` with `Permanent`; Postmark `HardBounce`; SendGrid `bounce` | `hard_bounce` | permanent suppression |
| SES `Complaint`; Postmark `SpamComplaint`; SendGrid `spamreport` | `complaint` | permanent suppression |
| SES `Transient`; Postmark `SoftBounce`/`Transient`; SendGrid `deferred` | `soft_bounce` | recorded; suppression after N events in the window, with expiry |
| Postmark `Blocked`/`DMARC`; SendGrid `dropped` | `dropped` | recorded for manual review, **never** suppressed automatically |

Rules that apply on every request:

- a hard bounce or complaint upgrades an active soft-bounce suppression to permanent;
- an address that already has a permanent suppression is left alone;
- webhook retries are idempotent: events are deduplicated per provider event id, so a
  retried report is counted as `duplicates` and not counted twice toward the threshold;
- every automatic suppression writes an `EMAIL_SUPPRESSED` activity-log entry naming the
  provider, the event, the address, the reason and the message id (classified as important
  so the anomaly gate cannot drop it).

The soft-bounce policy is per application: **threshold** (default 3 events), **window**
(default 24 hours) and **expiry after suppression** (default 30 days). Values outside the
ranges (1–100, 1–720 hours, 1–3650 days) fall back to the defaults when saved.

**SES (SNS).** Create an SNS topic and add it as the SES destination for **Bounce** and
**Complaint** notifications, then subscribe an HTTPS endpoint pointing at the URL above.
SNS sends a `SubscriptionConfirmation` first; the API verifies the SNS signature, checks
that `TopicArn` equals the configured ARN and confirms the subscription itself (the
confirmation URL must be an AWS SNS host). `SigningCertURL` is likewise required to be an
AWS SNS host. The configured topic ARN is also enforced for every notification, so a
notification from another topic is rejected.

**SendGrid.** Enable *Signed Event Webhook Requests* in the Event Webhook settings, choose
Bounce, Dropped, Spam Report and Deferred, and paste the endpoint URL. Copy the
verification key SendGrid shows (base64 SubjectPublicKeyInfo, ECDSA P-256) into the
application. The API verifies `X-Twilio-Email-Event-Webhook-Signature` over the timestamp
plus the raw body and rejects a timestamp more than ten minutes old.

**Postmark.** Add the webhook URL with basic-auth username `postmark` and a token of your
choice, subscribe Bounce and Spam Complaint, and paste the token into the application.
The token is stored only as a bcrypt hash and can be replaced later by entering a new value
(leaving the field empty keeps the current hash).

### Self-hosted SMTP: DSN/ARF mailbox

For self-hosted mail, the API can poll a mailbox for Delivery Status Notifications
(RFC 3464) and abuse reports (RFC 5965) instead of receiving a webhook. The reader is
opt-in per application in **Applications → Edit → DSN / ARF Mailbox**:

- **Enable** the reader for the application.
- **IMAP**: host (TLS, typically port 993), username and password. The password is
  encrypted at rest with the webhook encryption keyring (`WEBHOOK_SECRET_ENCRYPTION_KEY`
  must be set to save it) and is never returned by the API; leaving the field empty keeps
  the stored password. The reader needs the plaintext to log in, so the password cannot be
  hashed; rotating the master key and dropping the previous key means re-entering the DSN
  password (or re-saving it while the previous key is still configured).
- **Maildir** (alternative): an absolute path to a local Maildir. The reader checks `new/`
  and unflagged `cur/` files; no password or encryption key is needed.
- Process-wide settings: `EMAIL_DSN_POLL_INTERVAL_MINUTES` (default 5) and
  `EMAIL_DSN_MAILBOX` (default `INBOX`).

Delivery path: the API's outbound envelope sender (SMTP MAIL FROM, normally the configured
From address) receives DSNs, so point that address — or a dedicated `dsn@…` mailbox used as
the envelope sender — at the mailbox the reader polls. For Postfix, set
`notify_classes = bounce, delay` (plus the default resource/software classes) so soft
failures produce DSNs too, and deliver `bounce@…` to that mailbox (virtual mailbox or
alias). ARF complaints come from the mailbox provider's feedback loop addressed to the same
envelope sender; the reader maps `Feedback-Type: abuse` to a complaint.

Rules: status 5.x.x (or `Action: failed` with a permanent status) → hard bounce; status
4.x.x or `Action: delayed` → soft bounce (the application threshold/window/expiry apply);
ARF `Feedback-Type: abuse` → complaint; delivered/relayed reports, fraud feedback and any
non-report mail are ignored. Every report is deduplicated by Message-ID + recipient and
classified by the same handler as the provider webhooks, so `EMAIL_SUPPRESSED` entries and
soft-bounce counting work identically. A message is marked seen (IMAP `\Seen`; Maildir
moved to `cur/` with the `S` flag) only after its events are stored; messages are never
deleted. A message that cannot be parsed stays unread, is logged, and is retried on the
next poll. A mailbox or network failure is logged and retried on the next interval; one
application's failure does not stop the others.



## Sender verification

Mail from `FromAddress` is only trusted if the domain publishes the records receivers
check. The API can inspect them for you: *Email Servers* → the shield icon on a row, or

```bash
curl -sX POST "http://localhost:8080/admin/email-servers/$CONFIG_ID/verify-sender?refresh=1" \
  -H "X-Admin-API-Key: $ADMIN_KEY" | jq
```

The check does three DNS lookups on the From domain:

| Record | Where | What a good result looks like |
|---|---|---|
| SPF | `TXT example.com` | exactly one `v=spf1 …` record that authorises your provider |
| DKIM | `TXT <selector>._domainkey.example.com` | a `v=DKIM1; p=…` record |
| DMARC | `TXT _dmarc.example.com` | `v=DMARC1; p=quarantine` or `p=reject` |

Statuses are `pass`, `warn` and `fail` per record, and the overall result is the worst
one. Missing SPF/DKIM/DMARC is a `warn`, not a failure — mail still delivers, it just
lands in spam more often. `fail` means the lookup itself could not be answered.

DKIM needs a selector, which is provider-specific, so the API probes the common ones
(`default`, `google`, `selector1`, `selector2`, `s1`, `s2`, `k1`, `mail`). If your
provider uses a custom selector, publish it under one of those names or expect a `warn`.

The report is stored on the SMTP config with its timestamp and reused for one hour;
`refresh=1` (or the *Re-check now* button) forces a new lookup.

### Worked example: SendGrid

1. **SPF** — add `include:sendgrid.net` to the existing record:
   `v=spf1 include:sendgrid.net include:_spf.google.com -all` (one record only).
2. **DKIM** — SendGrid hands you two CNAMEs (`s1._domainkey`, `s2._domainkey`). Once they
   resolve, the check finds a TXT record for `s1` and reports `pass`.
3. **DMARC** — start with `v=DMARC1; p=none; rua=mailto:dmarc@example.com`, watch the
   reports for a week, then move to `p=quarantine` and finally `p=reject`.

The check reports the record contents it found, so an unexpected value (for example two
SPF records, which receivers treat as `permerror`) is visible in the GUI without leaving
the page.

## Deliverability checklist

- Use a dedicated subdomain (e.g. `auth.example.com`) and publish SPF, DKIM and DMARC.
- Set the `From` address to that subdomain, not a consumer mailbox.
- Keep verification and reset links absolute and on the same domain users trust.
- If a link goes to a frontend page, configure the application's `frontend_url` and the
  link paths (`verify_email_path`, `reset_password_path`, `magic_link_path`).
- Never put secrets in a template; variables are stored in plain text in the database.

## Testing

```bash
# send a test email through the application's sender
curl -sX POST http://localhost:8080/admin/apps/$APP/email-test \
  -H "X-Admin-API-Key: $ADMIN_KEY" -H "Content-Type: application/json" \
  -d '{"to_email":"you@example.com"}'
```

The GUI has the same action behind *Email Servers → Test*. Delivery failures are logged
with the SMTP response; the API does not retry a failed send.
