# Configuration

The API reads configuration from environment variables, with `.env` loaded on startup
(existing environment variables win). Every value can be inspected and many can be
overridden per application from the admin GUI.

## Core

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | HTTP listen port |
| `SHUTDOWN_TIMEOUT_SECONDS` | `30` | Graceful shutdown budget for draining in-flight HTTP requests and the webhook worker; `/readyz` flips to 503 when draining starts. |
| `ADMIN_API_KEY` | — | Key for `X-Admin-API-Key` (`/admin/*`) |
| `ADMIN_SESSION_EXPIRATION_HOURS` | `8` | Admin GUI session lifetime |
| `ADMIN_STEP_UP_ENABLED` | `true` | Require recent local re-authentication (password plus enabled 2FA) for sensitive admin GUI actions; set `false` for rollback. |
| `ADMIN_EMAIL` | — | Recipient for system notifications (API key expiry) |
| `ADMIN_URL` | — | Base URL used in admin-facing links |
| `TRUSTED_PROXIES` | empty (trust no proxy) | Comma-separated IP addresses/CIDRs of reverse proxies whose `X-Forwarded-For`/`X-Real-IP` headers may be trusted. With an empty value the TCP peer address is used and client-supplied forwarding headers are ignored; rate limits, IP rules and audit entries all use the resolved client IP. Set this only to addresses of your own proxy (e.g. `127.0.0.1` or the proxy's private IP/CIDR). |
| `FRONTEND_URL` | `http://localhost:5173` | Default frontend used in emails |
| `PUBLIC_URL` | `http://localhost:8080` | Public base URL (OIDC issuer, SAML IdP metadata/SSO/SLO URLs, links) |

## Database and Redis

| Variable | Default | Purpose |
|---|---|---|
| `DB_HOST` / `DB_PORT` | — / `5432` | PostgreSQL |
| `DB_USER` / `DB_PASSWORD` / `DB_NAME` | — | Credentials and database |
| `DB_MAX_OPEN_CONNS` | — (unlimited) | Maximum open connections; empty/0 keeps Go's default. Starting point: 25 per instance, at or below PgBouncer's pool size if you use one |
| `DB_MAX_IDLE_CONNS` | — (2) | Idle connections kept; starting point: 5 |
| `DB_CONN_MAX_LIFETIME_MINUTES` | — (no limit) | Recycle a connection after this age; starting point: 30 |
| `DB_CONN_MAX_IDLE_TIME_MINUTES` | — (no limit) | Close an idle connection after this time; starting point: 10 |
| `DB_POOL_BACKPRESSURE_MODE` | `off` | `off` keeps the previous behavior (requests wait for a connection). `reject` returns `503` plus `Retry-After` when in-use connections reach the threshold. Requires `DB_MAX_OPEN_CONNS > 0`; probes (`/livez`, `/readyz`), `/health` and `/metrics` are never rejected. Invalid mode/threshold/retry values stop startup. |
| `DB_POOL_BACKPRESSURE_THRESHOLD_PERCENT` | `80` | Percentage of `DB_MAX_OPEN_CONNS` at which `reject` mode starts shedding new requests (1–100). |
| `DB_POOL_BACKPRESSURE_RETRY_AFTER_SECONDS` | `5` | `Retry-After` value sent with pool-saturation `503`s. |
| `REDIS_ADDR` | — | `host:port` |
| `REDIS_PASSWORD` | — | Optional |
| `REDIS_DB` | `0` | Logical database |
| `REDIS_NOTIFY_KEYSPACE_EVENTS` | — | Set `Ex` for session-group expiry events |
| `RATE_LIMIT_REDIS_FAILURE_MODE` | `fallback` | What rate-limit middleware does when Redis errors: `fallback` uses per-instance in-memory counters (limited shared protection); `fail_closed` rejects affected requests with `503` so shared throttling is never silently weakened. Invalid values stop startup. |

The API **fails fast** if PostgreSQL or Redis is unreachable: a broken dependency is not
allowed to serve half-working authentication. Connection-pool values must be
non-negative integers; an invalid value stops startup with a message naming the
variable, and the effective limits are logged at startup.

## Tokens

| Variable | Default | Purpose |
|---|---|---|
| `JWT_SECRET` | — | HMAC key; use at least 32 random characters |
| `ACCESS_TOKEN_EXPIRATION_MINUTES` | `15` | Access token lifetime |
| `REFRESH_TOKEN_EXPIRATION_HOURS` | `720` | Refresh token lifetime |
| `OAUTH_STATE_SECRET` | `JWT_SECRET` | HMAC key for OAuth `state` (≥ 32 bytes) |
| `OAUTH_STATE_COOKIE_BINDING` | `true` | Bind the state to the initiating browser |
| `OAUTH_STATE_COOKIE_SAMESITE` | `none` | `none` for cross-site frontends, `lax`/`strict` for same-site |

Per-application overrides: `access_token_ttl_minutes` and `refresh_token_ttl_hours`
(0 = use the global value).

## Webhooks

| Variable | Default | Purpose |
|---|---|---|
| `WEBHOOK_SECRET_ENCRYPTION_KEY` | — | Base64-encoded 32-byte AES key that encrypts webhook signing secrets at rest (`secret_enc`). Required as soon as any webhook endpoint exists: without it the API refuses to start rather than deliver payloads it cannot sign. Plaintext rows from older versions are encrypted automatically at startup. |
| `WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION` | `1` | Key version stored on new ciphertext. Set explicitly when rotating. |
| `WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS` | — | Rotation only: the previous key, used to decrypt rows that still carry the old version. |
| `WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION` | — | Version written by the previous key. Must differ from the current version. |
| `WEBHOOK_ALLOW_PRIVATE_HOSTS` | empty | Comma-separated exact internal hosts or `host:port` entries allowed as webhook destinations despite private/loopback IP checks. No wildcards/CIDRs; keep empty for internet-facing deployments. |
| `SCIM_ALLOW_PRIVATE_HOSTS` | empty | Comma-separated exact internal hosts or `host:port` entries allowed as [outbound SCIM targets](40-scim-targets.md) despite private/loopback IP checks. These hosts may also use `http`. No wildcards/CIDRs. |
| `AI_ENABLED` | empty | `true`/`false` override for the AI assistant master switch (`ai_settings.enabled`). Empty uses the stored value. |
| `AI_PROVIDER` | empty | Overrides the stored AI provider (`openai-compatible` or `anthropic`). |
| `AI_BASE_URL` | empty | Overrides the provider base URL. Empty in the DB uses the provider default; public hosts require `https`, loopback/private may use `http` with a warning. |
| `AI_MODEL` | empty | Overrides the stored model id (Azure: deployment name). |
| `AI_API_KEY` | empty | Runtime-only provider key override; never stored in the database or echoed. When empty the encrypted DB key is used. |
| `AI_API_VERSION` | empty | Overrides the Azure OpenAI API version (or Anthropic `anthropic-version`). |
| `AI_MAX_OUTPUT_TOKENS` | stored default 1024 | Overrides the per-request output token cap (max 32768). |
| `AI_TEMPERATURE` | stored default 0.2 | Overrides the default sampling temperature (0–2). |
| `AI_TIMEOUT_SECONDS` | stored default 60 | Overrides the provider request timeout (1–600). |
| `AI_CONVERSATION_RETENTION_DAYS` | `30` | Assistant conversations whose last activity is older than this are deleted by the retention worker (runs at startup and every 6 hours). |
| `AI_RATE_LIMIT_PER_MINUTE` | `30` | Per-admin **and per-GUI-session** assistant message limit in a one-minute sliding window. The limiter is in-process, so it is per API instance; use the admin GUI's protected access and reverse-proxy limits for multi-instance deployments. |
| `AI_DAILY_TOKEN_LIMIT` | unlimited | Optional per-admin per-organisation daily token cap (input + output tokens, UTC day). When reached the assistant refuses further turns until tomorrow; the GUI remains usable. |
| `AI_MAX_STEPS` | `8` | Maximum provider/tool steps in one assistant turn before it fails with a max-step error. |

Rotation keeps both keys loaded: new writes use the current key, old rows decrypt with the
previous one, and `make reencrypt-webhooks` rewrites the stored secrets. The service
refuses to start when a row names a version no configured key can read. Full procedure in
the [operations runbook](26-runbook.md).

See [Webhooks](../integrate/13-webhooks.md) for the endpoint behaviour and the rotation
procedure.

## Email DSN/ARF mailbox reader

| Variable | Default | Purpose |
|---|---|---|
| `EMAIL_DSN_POLL_INTERVAL_MINUTES` | `5` | How often applications with the mailbox reader enabled are polled |
| `EMAIL_DSN_MAILBOX` | `INBOX` | IMAP mailbox read for DSN/ARF reports |

Per-application settings (enabled, IMAP host/port/username/password or a Maildir path) are
in **Applications → Edit → DSN / ARF Mailbox**. The IMAP password is encrypted with
`WEBHOOK_SECRET_ENCRYPTION_KEY`; a Maildir path needs no key. See [Email](21-email.md).

## Logging

| Variable | Default | Purpose |
|---|---|---|
| `GORM_LOG_LEVEL` | `info` | SQL logging: `silent`, `error`, `warn`, `info`. `cmd/setup` always connects silently so its prompts stay readable. |

## Social providers

```
GOOGLE_CLIENT_ID / GOOGLE_CLIENT_SECRET / GOOGLE_REDIRECT_URL
FACEBOOK_CLIENT_ID / FACEBOOK_CLIENT_SECRET / FACEBOOK_REDIRECT_URL
GITHUB_CLIENT_ID / GITHUB_CLIENT_SECRET / GITHUB_REDIRECT_URL
```

Credentials can also be stored per application in the GUI (*Applications → OAuth*), which
is required for multi-tenant deployments.

## OIDC provider

| Variable | Default | Purpose |
|---|---|---|
| `OIDC_ENABLED` | `false` | Master switch for `/oidc/*` |
| `OIDC_ID_TOKEN_EXPIRATION_MINUTES` | `60` | ID token lifetime |
| `OIDC_AUTH_CODE_EXPIRATION_MINUTES` | `10` | Authorization code lifetime |
| `OIDC_DEFAULT_APP_ID` | `0000…0001` | Target of `/.well-known/openid-configuration` |

## SAML IdP (applications)

| Variable | Default | Purpose |
|---|---|---|
| `SAML_IDP_ALLOW_INSECURE_SP_URLS` | `false` | Development-only exception allowing `http://localhost`/loopback SP entity/ACS/SLO URLs. Keep false in production. |

The app signing key uses the existing `WEBHOOK_SECRET_ENCRYPTION_KEY`/previous-version
keyring. `PUBLIC_URL` must be externally reachable for metadata, SSO and SLO URLs, and
Redis must be available fail-closed for SAML login/replay state. See
[SAML IdP for applications](36-saml-idp.md).

## WebAuthn

```
WEBAUTHN_RP_ID=localhost            # registrable domain, no scheme/port
WEBAUTHN_RP_NAME="Auth API"
WEBAUTHN_RP_ORIGINS=http://localhost:8080
```

`RP_ID` must match the domain users see in the browser; origins must list every frontend
origin allowed to create passkeys. Wrong values produce `SecurityError` in the browser.

## SMS

```
SMS_PROVIDER=twilio
SMS_TWILIO_ACCOUNT_SID=AC…
SMS_TWILIO_AUTH_TOKEN=…
SMS_TWILIO_FROM_NUMBER=+1555…
```

Without a provider SMS is disabled and SMS 2FA / SMS recovery are unavailable. The same
credentials power both.

## CORS and trusted-device cookies

| Variable | Default |
|---|---|
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000,http://localhost:5173,http://localhost:5174,http://localhost:5175,http://localhost:8080` |
| `CORS_ALLOWED_METHODS` | `GET,POST,PUT,DELETE,OPTIONS,HEAD` |
| `CORS_ALLOWED_HEADERS` | `Origin,Content-Type,…` (includes `Authorization`, `X-App-ID`) |
| `CORS_ALLOW_CREDENTIALS` | `true` |
| `TRUSTED_DEVICE_COOKIE_SAMESITE` | `none` (use `lax` for same-site deployments) |

CORS is also editable from the GUI (*Settings → CORS*).

## Session groups and GeoIP

| Variable | Default | Purpose |
|---|---|---|
| `SESSION_GROUP_EXPIRY_REVOCATION_ENABLED` | `true` | Revoke peer sessions on expiry |
| `SESSION_GROUP_EXPIRY_SCAN_INTERVAL` | `5m` | Fallback scan interval |
| `SESSION_GROUP_KEYSYSPACE_NOTIF_ENABLED` | `true` | Listen to Redis expiry events |
| `GEOIP_DB_PATH` | — | MaxMind database for IP rules / anomaly detection |

## Precedence, again

```
environment  →  application (database)  →  built-in default
```

An environment variable always wins over the GUI. If a setting "does not stick", check the
environment before filing a bug — the GUI shows the effective value in *Settings → Info*.

