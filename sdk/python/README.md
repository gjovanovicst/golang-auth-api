# Auth API Python client

Python 3.10+ client for the public Auth API: authentication (including magic-link
request/verify and passkey list/rename/delete), OIDC relying-party helpers
and ID-token verification, enterprise SSO, profile/social/session self-service,
2FA/phone/trusted devices, activity logs and webhook HMAC verification.

```bash
pip install gj-auth-api-client==0.2.0
```

```python
from gj_auth_api import AuthClient

with AuthClient("https://auth.example.com", "00000000-0000-0000-0000-000000000001") as client:
    client.login("user@example.com", "Str0ng!Passw0rd")
    user = client.profile()
```

The 0.2.0 client targets server API v2.4.0. The SDK is synchronous by default (`AuthClient`)
and also provides `gj_auth_api.asyncio.AsyncAuthClient` using `httpx.AsyncClient`. Both use `httpx` and
`PyJWT[crypto]`; tokens live in a pluggable `TokenStore` (in-memory by default), refresh
once on HTTP 401, and never send admin or SCIM keys. SSO exchange is browser-bound;
server-side callers can forward the browser cookie with `exchange_sso(code, cookie=...)`.

See the full guide: [Python SDK](https://github.com/gjovanovicst/golang-auth-api/blob/main/docs/user/integrate/17-python-sdk.md).
