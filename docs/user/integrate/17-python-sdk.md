# Python SDK

Compatibility and per-tier coverage: [SDK parity and compatibility](18-sdk-compatibility.md).

A Python 3.10+ client for the public API. `AuthClient` is synchronous; the 0.2.0 client
adds `gj_auth_api.asyncio.AsyncAuthClient` using `httpx.AsyncClient`. It targets server API
v2.4.0 and uses `httpx` for HTTP and `PyJWT[crypto]` for ID-token verification; admin API
keys, SCIM tokens and browser WebAuthn/social helpers are intentionally out of scope.

```bash
pip install gj-auth-api-client==0.2.0
```

```python
from gj_auth_api import AuthClient

client = AuthClient(
    "https://auth.example.com",
    "00000000-0000-0000-0000-000000000001",
    timeout=30,
)
client.login("user@example.com", "Str0ng!Passw0rd")
user = client.profile()
```

Tokens live in a `TokenStore`; the default `MemoryTokenStore` is thread-safe and safe for
concurrent async use. Supply your own to persist across processes. A 401 with a stored
refresh token triggers one refresh and retry; concurrent calls share the in-flight refresh.
`logout()` revokes and clears; `delete_account(password)` clears local tokens only after
the API confirms deletion.

## Async client

```python
from gj_auth_api import AsyncAuthClient

async with AsyncAuthClient(
    "https://auth.example.com",
    "00000000-0000-0000-0000-000000000001",
) as client:
    await client.login("user@example.com", "Str0ng!Passw0rd")
    user = await client.profile()
    await client.logout()
```

`AsyncAuthClient` mirrors the sync client's I/O methods and shares its models, errors,
token types and OIDC/JWKS helpers. `refresh()` coalesces concurrent callers into one
in-flight request; a custom `TokenStore` must be safe for concurrent calls. Pure helpers
(`authorization_url`, `sso_start_url`, `set_tokens`, `clear_tokens`) remain synchronous.

## Authentication and self-service

The client mirrors the Go/TS public surface:

```python
client.register("user@example.com", "Str0ng!Passw0rd")
client.verify_email(token_from_email)
client.update_profile({"name": "New Name", "locale": "en-US"})
client.update_email("new@example.com", current_password)
client.update_password(current_password, new_password)
client.set_password(initial_password)
client.social_accounts()
client.unlink_social_account("social-account-id")
client.sessions()
client.revoke_session("session-id")
client.revoke_all_sessions()

client.request_magic_link("user@example.com")
client.verify_magic_link(token_from_email)
client.passkeys()
client.rename_passkey("passkey-id", "Work laptop")
client.delete_passkey("passkey-id")
```

The convenience objects `ProfileUpdate`, `Tokens`, `User`, `Session`, and
`SocialAccount` are exported from `gj_auth_api`.

## 2FA, phone and trusted devices

```python
setup = client.generate_totp()
client.verify_totp_setup(code)
client.enable_2fa()
client.disable_2fa(current_2fa_code)

client.generate_recovery_codes(current_2fa_code)
client.enable_email_2fa()
client.enable_sms_2fa()
client.add_backup_email("backup@example.com")
client.verify_backup_email(token_from_email)
client.backup_email_status()
client.add_phone("+12125551234")
client.verify_phone("123456")
client.remove_phone()
client.trusted_devices()
client.revoke_all_trusted_devices()
```

`disable_2fa` requires the current verification code; the older code-less call is not
supported. `verify_backup_email` uses the public verification-link endpoint and does not
send a bearer token. Recovery codes are returned once; do not log them.

## Activity logs

```python
page = client.activity_logs(page=1, limit=20, event_type="LOGIN")
log = client.activity_log("log-id")
types = client.activity_log_event_types()
export = client.export_activity_logs(format="json")
csv = client.export_activity_logs(format="csv")
```

JSON exports expose `export.json` (`data`, `count`, `truncated`, `exported_at`); CSV
exports expose `export.csv` with the UTF-8 BOM stripped and `export.truncated` from the
`X-Export-Truncated` header.

## Enterprise SSO

```python
providers = client.sso_providers()
url = client.sso_start_url(providers.providers[0].id, "https://app.example.com/sso/callback")
# redirect the browser to url, then after the IdP callback:
tokens = client.exchange_sso(sso_code, cookie=browser_cookie_header)
```

The exchange is bound to the browser that started the login. A server-side BFF can pass the
browser's cookie header explicitly; never log the state cookie or exchange code. The SDK
will not put tokens in the start URL.

## OIDC relying party

```python
from gj_auth_api import AuthorizationRequest, generate_pkce, random_state

config = client.oidc_discovery()
pkce = generate_pkce()
state = random_state()
url = client.authorization_url(config, AuthorizationRequest(
    client_id="my-spa",
    redirect_uri="https://app.example.com/callback",
    state=state,
    nonce="nonce-1",
    code_challenge=pkce.challenge,
))
tokens = client.exchange_code(config, code, redirect_uri, "my-spa", code_verifier=pkce.verifier)
claims = client.verify_id_token(config, tokens.id_token, "my-spa", nonce="nonce-1")
```

`verify_id_token` checks the RS256 signature using cached JWKS, `iss`, `aud`, `exp`/`iat`
(30-second leeway), and the supplied `nonce`; an unknown `kid` triggers one key-set
refetch. `IdTokenError.code` is one of `signature`, `issuer`, `audience`, `nonce`,
`expired`, `not_yet_valid`, `malformed` or `key_not_found`.

## Webhook signatures

```python
from gj_auth_api import sign_webhook_payload, verify_webhook_signature

raw_body = request.body
if not verify_webhook_signature(endpoint_secret, raw_body, signature_header):
    return Response(status_code=401)
```

`sign_webhook_payload` produces `sha256=<hex>`; verification compares the raw body in
constant time. Do not re-marshal JSON before verifying.

## Browser-only flows

WebAuthn/passkey registration/login ceremonies, WebAuthn 2FA and social-login browser
navigation require a browser (`navigator.credentials` and browser cookies). The Python SDK
does not create or collect credentials or private keys; use the TypeScript browser helpers
for those ceremonies and Python for server-side API work. Do not use admin keys from
browser code.

## Tests and contract suite

Unit tests use `httpx.MockTransport` and do not need a server:

```bash
cd sdk/python
python -m pip install -e ".[dev]"
python -m pytest -q
```

The live contract test reads the shared fixture generated by `make contract-fixture` and is
included in `make sdk-contract` alongside Go and TypeScript. The fixture must be generated
before running the contract test; `pytest` skips it when the fixture is absent.
