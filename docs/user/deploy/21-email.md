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

**Decision record (ingestion).** This release ships the store, the enforcement and the
admin surface; bounces enter the list through the API or the GUI. Automatic ingestion is
deliberately split out: provider adapters (SES/SNS, SendGrid Event Webhook, Postmark) and
an SMTP DSN reader each need their own authentication model and payload verification, and
the classification rules (how many soft bounces before suppressing) deserve their own
review. Until they land, wire your provider's bounce webhook to a small function that
POSTs to the admin API above.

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
