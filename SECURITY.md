# Security Policy

## Supported Versions

Security fixes land on `main` and in the current minor release line (`2.4.x`). Older
releases do not receive backports.

| Version | Supported |
|---------|-----------|
| `main` (next v2.5) | Yes |
| `2.4.x` | Yes |
| Older releases | No |

## Reporting a Vulnerability

Please **do not** open a public issue, pull request or discussion for a security problem.

**Preferred channel:** open a private report through GitHub's
[private vulnerability reporting](https://github.com/gjovanovicst/golang-auth-api/security/advisories/new)
(Security → Advisories → Report a vulnerability). The report, the discussion and the fix stay
private until an advisory is published.

**Alternative:** email the maintainer at **gjovanovic.st@gmail.com** with the subject line
`SECURITY: golang-auth-api`.

Please include:

- the affected component/endpoint and the commit or version you tested
- reproduction steps or a proof of concept
- the potential impact and any suggested remediation
- whether you want to be credited, and under which name/handle

What to expect:

- acknowledgement within 48 hours
- an initial assessment and a remediation plan within 7 days
- coordinated disclosure: an advisory is published and a CVE is requested through GitHub Security
  Advisories by the maintainer once the fix is available — normally within 90 days of the report
- credit in the published advisory unless you ask to stay anonymous

Recent advisories are listed on the repository's
[Security Advisories](https://github.com/gjovanovicst/golang-auth-api/security/advisories) page.
## Security Architecture

### Authentication

- **JWT Tokens** — Short-lived access tokens (15 min default) and long-lived refresh tokens (720 hours default)
- **Token Type Enforcement** — JWT claims include a `type` field (`"access"` or `"refresh"`); middleware rejects refresh tokens used as access tokens
- **Token Blacklisting** — Redis-backed token blacklisting for immediate logout and user deactivation
- **Password Hashing** — bcrypt with cost factor 12 (above OWASP minimum recommendation of 10)
- **Two-Factor Authentication** — TOTP-based 2FA with recovery codes

### Admin GUI Security

- **Session Management** — Redis-backed sessions with cryptographically random 256-bit session IDs
- **Cookie Security** — HttpOnly, Secure (in production), SameSite=Strict
- **CSRF Protection** — Token-based CSRF protection on all mutation endpoints; tokens validated using `crypto/subtle.ConstantTimeCompare` to prevent timing attacks
- **Rate Limiting** — GUI login rate-limited to 5 attempts per 60 seconds per IP, with hard lockout after 10 attempts for 15 minutes. During login, admin 2FA verification allows 5 requests per temporary login token (a blocked request invalidates the token) and also revokes the temporary token after 5 failed codes per admin account; 2FA email resend allows 3 requests per 10 minutes per temporary token. The temporary login token is single-use on success.
- **Admin Setup** — Initial admin account created via CLI wizard with masked password input

### API Security

- **Rate Limiting** — Applied to all public authentication endpoints:
  - `/register` — 3 requests/minute per IP
  - `/login` — 5 requests/minute per IP, lockout after 10 attempts for 15 minutes
  - `/refresh-token` — 10 requests/minute per IP
  - `/forgot-password` — 3 requests/minute per IP
  - `/reset-password` — 5 requests/minute per IP
  - `/2fa/login-verify` — 5 requests/minute per IP, lockout after 10 attempts for 15 minutes
- **Per-Application Overrides** — the login, registration, 2FA and remaining `api:*`
  limiter classes can raise or lower their per-minute limit per application (GUI →
  Applications → Rate Limits). The policy is cached per application in Redis and
  invalidated when the application is saved; GUI and OIDC limiters are not overridable.
- **In-Memory Fallback / Fail-Closed** — By default rate limiting continues with per-instance memory when Redis is unavailable (`RATE_LIMIT_REDIS_FAILURE_MODE=fallback`), which weakens shared throttling during a Redis outage. Operators can set `RATE_LIMIT_REDIS_FAILURE_MODE=fail_closed` to reject affected limiter checks with `503` instead of serving auth traffic without shared throttling. Redis errors, fallback checks and fail-closed rejections are exported as `rate_limit_redis_errors_total`, `rate_limit_fallbacks_total` and `rate_limit_fail_closed_rejections_total`.
- **API Key Authentication** — SHA-256 hashed API keys for admin and per-application access; raw keys shown once at creation. DB-backed admin and app keys enforce resource scopes on every `/admin/*`, `/app/:id/*` and admin `/metrics` route (`resource:read` / `resource:write`, `resource:*`, broad `admin:read`/`admin:write` or `app:read`/`app:write`, or `*`); an empty scope list denies all API access. The static `ADMIN_API_KEY` environment key is unrestricted by design. Scope mapping is covered by a route-inventory test so a new admin/app route without a scope resource fails CI; `/metrics` requires `metrics:read`, `admin:read` or `*`.
- **Admin 2FA login hardening** — the GUI 2FA verification and resend routes are rate-limited per temporary login token; after the attempt limit the temporary login token is invalidated. The API 2FA verification route is rate-limited per IP.
- **Client IP / trusted proxies** — `TRUSTED_PROXIES` defaults to empty (trust no proxy), so `X-Forwarded-For`, `X-Real-IP` and similar headers from arbitrary clients are ignored. Rate limits, IP allow/deny rules and audit entries use the Gin resolved client IP (`c.ClientIP()`); only explicitly listed reverse proxy IPs/CIDRs may supply forwarding headers.
- **OIDC consent binding** — the OIDC consent token is a signed, expiring token that embeds the authenticated user only after a successful login or existing OIDC session; consent submission takes the user from that token (never from a posted `user_id`), and the token's app id must match the endpoint app.
- **Webhook Secret Encryption** — signing secrets are stored as AES-256-GCM ciphertext (`secret_enc`, key version per row); the plaintext is shown once at creation or rotation and the legacy `secret` column is emptied. The service refuses to start when the key is missing but rows depend on it. The master key itself can be rotated with a versioned keyring (`WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS`) plus `make reencrypt-webhooks` — no endpoint secret has to be handed out again
- **Webhook outbound destination validation** — webhook URLs require public `http`/`https`; embedded credentials, localhost, loopback/private/link-local/CGNAT/metadata IPs and non-HTTP schemes are rejected at registration and revalidated at delivery. DNS results are checked per dial inside `DialContext`, redirects are refused, and proxy environment settings are ignored. Explicit internal receivers require exact `WEBHOOK_ALLOW_PRIVATE_HOSTS` entries (no wildcards/CIDRs).
- **Input Validation** — All request DTOs validated with struct tags; password fields capped at 128 characters to prevent bcrypt DoS
- **Error Sanitization** — Internal error details never exposed to API clients

### Enterprise federation (OIDC/SAML/SCIM)

- **Verified-domain trust gate** — OIDC/SAML identities must assert a verified email on a
  DNS TXT-verified organisation domain (and the provider's allowed domains). OIDC verifies
  the ID token against the IdP JWKS (signature, issuer, audience, expiry, nonce, `azp`) and
  accepts standard `email_verified` or Entra's `verified_primary_email`; SAML uses a vetted
  XML-signature/response validator with InResponseTo, destination, conditions, clock and
  assertion-replay checks. State/RelayState transactions are single-use, browser-bound and
  stored in Redis; one-time exchange codes (60 s) keep raw tokens out of callback URLs.
- **Secrets** — OIDC client secrets are write-only and AES-256-GCM encrypted with the
  versioned webhook keyring; provider responses expose only a stored/not-stored flag.
  SCIM tokens are SHA-256 hashed. Admin membership/provider/policy mutations are
  CSRF-protected (GUI) and `ADMIN_ACTION` audited; no request bodies or secrets are logged.
- **SSO policy and break-glass** — `required` blocks local app password login only for
  verified-domain identities where an enabled provider accepts the domain. The admin GUI
  local password+2FA login is a separate path and remains available for break-glass; owners
  can set the policy back to `optional`/delete it.
- **Tests and runbook** — the [Federation Security Matrix](docs/features/FEDERATION_SECURITY_MATRIX.md)
  maps the offline OIDC/SAML/SCIM tests to each control; the
  [Federation Operations Runbook](docs/user/deploy/32-federation-operations-runbook.md) covers
  IdP/certificate/key rotation, domain transfer, outage, incident response and rollback.
- **v2.6 enterprise identity** — the
  [Enterprise Identity Security Matrix](docs/features/ENTERPRISE_IDENTITY_SECURITY_MATRIX.md) covers the
  SAML IdP for applications, admin GUI SSO, step-up authentication and shared SSO state.

### HTTP Security Headers

All responses include the following security headers:

| Header | Value | Purpose |
|--------|-------|---------|
| X-Frame-Options | DENY | Prevents clickjacking |
| X-Content-Type-Options | nosniff | Prevents MIME-type sniffing |
| Referrer-Policy | strict-origin-when-cross-origin | Limits referrer leakage |
| X-XSS-Protection | 0 | Disables legacy XSS filter (CSP is used instead) |
| Permissions-Policy | camera=(), microphone=(), geolocation=(), payment=() | Restricts browser features |
| Content-Security-Policy | Route-aware (strict for API, relaxed for GUI) | Controls resource loading |
| Strict-Transport-Security | max-age=31536000; includeSubDomains | Enforces HTTPS (when TLS detected) |

### AI Assistant (admin-only)

- **Untrusted model context** — page context is limited to a safe `/gui` path, page name and
  an org-validated app id; page content, tool results and documentation snippets are treated
  as untrusted data. Tool results are wrapped in `<tool_data>...</tool_data>` delimiters and
  the system prompt forbids following instructions inside them.
- **Read tools / redaction** — read tools use explicit allowlist DTOs and org-scoped queries;
  password hashes, TOTP/recovery secrets, API-key material, OIDC client secret hashes,
  SMTP/DSN/ingestion secrets, webhook signing secrets, webhook payload/response bodies and
  activity-log details are never returned to the provider. Results are capped (10 s, 32 KB,
  bounded rows).
- **Confirmed writes** — write tools only create pending actions bound to admin,
  organisation, GUI session, conversation, canonical args hash and a 10-minute TTL. A
  CSRF-protected confirm route claims the action atomically; destructive tools require typed
  `DELETE`. The model cannot execute a write or bypass confirmation; the system prompt says
  not to claim success before confirmation. Successful execution writes exactly one
  `ADMIN_ACTION`; pending/cancelled/expired/failed actions write none. Secret-bearing
  operations (passwords, 2FA, API keys, SMTP/DSN, ingestion, OIDC client secrets, webhook
  secrets, AI provider/admin credentials) have no AI tool.
- **Image attachments** — the admin composer accepts up to three PNG/JPEG/WebP images (5 MB
  each, 10 MB total), validated by sniffed MIME on the server; SVG/HTML/other files are
  rejected. Images are sent only with the current turn to the configured vision-capable
  provider, are not persisted in conversations, and the UI warns that screenshots may
  contain secrets. Attachment content is untrusted input like tool data.
- **Cost/abuse controls** — per-admin and per-GUI-session message rate limit, per-turn max
  tool steps, max output tokens, provider timeout, context trimming, optional per-admin/
  org daily token cap (`AI_DAILY_TOKEN_LIMIT`), visible usage summary, provider 429/5xx/
  timeout fail-closed behavior, and a global kill switch (`AI_ENABLED`/settings) that keeps
  the GUI usable. Retention defaults to 30 days and conversations can be deleted per admin.
- **Provider configuration** — API keys are encrypted with the versioned webhook keyring or
  supplied via env; base URLs require HTTPS except loopback/private hosts, credentials in
  URLs are rejected and cross-host redirects are refused; the provider page displays a data
  egress notice. See [the assistant guide](docs/user/deploy/27-admin-assistant.md) for the
  threat model and new-tool checklist.

### AI Operations (v2.2)

- **Per-organisation provider isolation** — owner-level AI settings use a separate row per
  organisation; BYO keys are write-only AES-256-GCM ciphertext under the versioned keyring
  and never returned/logged. `AI_ENABLED`/deployment enabled is the global kill;
  `AI_ALLOW_ORG_PROVIDER_CONFIG=false` locks BYO. A selected BYO row that is incomplete or
  invalid fails closed and never falls back to the deployment provider; deployment env
  overrides do not replace a BYO row. Cross-organisation settings/usage targets return 404.
- **Budgets and usage privacy** — daily/monthly UTC token budgets, warning thresholds and an
  org per-admin limit that can only tighten the deployment cap are checked before provider
  calls. Provider-reported usage is authoritative; omitted usage is conservatively estimated
  and marked. Usage APIs/GUI return token counts and labels only, never prompts, responses,
  tool results or message content. An in-flight call may overshoot once before further calls
  are blocked.
- **Key rotation** — `reencrypt-ai` migrates deployment and organisation AI keys with
  dry-run, round-trip verification, idempotency and safe unknown-version failures. The
  [AI operations runbook](docs/user/deploy/33-ai-operations-runbook.md) covers provider-key
  and keyring rotation, budget stops, outage, incident and rollback.
- **Safe diagnostics** — `get_sso_status`, `get_scim_status` and `get_ai_status` are
  org-scoped allowlist tools that omit provider keys, client secrets, SAML metadata/certs,
  verification tokens, SCIM token hashes and request bodies. Failed SCIM API calls record a
  safe `SCIM_OPERATION_FAILED` summary (operation/status/SCIM type/actor only).
- **Surface** — the assistant remains admin-GUI-only; v2.2 adds no public/end-user chat,
  public token issuance or public conversation endpoints. The
  [AI Operations Security Matrix](docs/features/AI_OPERATIONS_SECURITY_MATRIX.md) maps the
  controls to offline tests.

### Database Security

- **Parameterized Queries** — All database queries use GORM's parameterized query builder (no raw SQL concatenation)
- **Multi-Tenant Isolation** — All user data scoped by `app_id` at the database level
- **Encrypted OAuth Secrets** — OAuth client secrets stored with `json:"-"` tag, never exposed in API responses
- **Signed, Single-Use OAuth State** — OAuth `state` tokens are HMAC-SHA256 signed, expire after 10 minutes, can be redeemed exactly once (nonce tracked server-side), and are bound to the initiating browser with an `HttpOnly` cookie — preventing state forgery, account-linking takeover, state replay and login CSRF
- **Bind Checks** — Signature comparison uses `hmac.Equal` and cookie comparison uses `crypto/subtle.ConstantTimeCompare` (no `==` on secrets)

### CORS

- **Production Mode** — Localhost origins are excluded from the CORS allowlist in release mode
- **Frontend URL Required** — Warning logged if `FRONTEND_URL` is not configured

## Security Scanning

Run the following before each release:

```bash
make security          # gosec static analysis + nancy dependency audit + govulncheck
make lint              # golangci-lint
go test -race ./...    # Race condition detection
govulncheck ./...      # Go vulnerability DB (source)
govulncheck -mode=binary bin/api   # Go vulnerability DB (release binary)
```

The module and CI require **Go 1.26.12+**; release binaries and Docker builder images
must use that patch level or newer. CI's security job runs `gosec` and `govulncheck`;
Nancy is retained as an optional OSS Index check because it needs `NANCY_TOKEN`.

`go test ./...` also includes security regression tests for authorization invariants:
OIDC consent user/app binding, API-key scope enforcement (including a route-inventory test
over `cmd/api/main.go` that fails when a new `/admin` or `/app` route has no scope mapping),
admin GUI 2FA attempt limits, and trusted-proxy/client-IP handling. Add a regression test
alongside every authorization or client-IP fix; a control without a test that fails when
the control is removed is not considered complete.

## JWT Secret Requirements

- Minimum 32 bytes (256 bits)
- The application will refuse to start if the secret is empty or too short
- Use a cryptographically random value in production

## Dependencies

Security-relevant Go dependencies:

- `golang.org/x/crypto/bcrypt` — Password hashing
- `github.com/golang-jwt/jwt/v5` — JWT token generation and validation
- `github.com/go-redis/redis/v8` — Redis session and rate limit storage
- `crypto/subtle` — Constant-time comparisons for CSRF tokens
- `crypto/sha256` — API key hashing

