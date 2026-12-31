from __future__ import annotations

import json
import time

import httpx
import jwt
import pytest
from cryptography.hazmat.primitives.asymmetric import rsa

from gj_auth_api import (
    ApiError,
    AuthClient,
    AuthorizationRequest,
    MemoryTokenStore,
    OIDCConfiguration,
    ProfileUpdate,
    Tokens,
    generate_pkce,
    sign_webhook_payload,
    verify_webhook_signature,
)

APP_ID = "00000000-0000-0000-0000-000000000001"
SECRET = "whsec_test_secret"
PAYLOAD = '{"id":"evt_1","type":"user.registered"}'
SIGNATURE = "sha256=aadea9440217331e89af319cd26879b445820d279577cff5965d77ca2ec14ab9"


def make_client(handler) -> AuthClient:
    return AuthClient(
        "http://auth.test",
        APP_ID,
        transport=httpx.MockTransport(handler),
        token_store=MemoryTokenStore(),
    )


def json_response(body, status=200, headers=None) -> httpx.Response:
    return httpx.Response(status, json=body, headers=headers or {})


def test_login_profile_and_refresh_once_on_401():
    calls: list[str] = []

    def handler(request: httpx.Request) -> httpx.Response:
        calls.append(f"{request.method} {request.url.path}")
        if request.url.path == "/login":
            return json_response({"access_token": "access-1", "refresh_token": "refresh-1"})
        if request.url.path == "/profile":
            if request.headers.get("Authorization") == "Bearer access-1":
                return json_response({"error": "expired"}, status=401)
            if request.headers.get("Authorization") == "Bearer access-2":
                return json_response({"id": "user-1", "email": "user@example.com", "email_verified": True})
        if request.url.path == "/refresh-token":
            assert json.loads(request.content) == {"refresh_token": "refresh-1"}
            return json_response({"access_token": "access-2", "refresh_token": "refresh-2"})
        raise AssertionError(f"unexpected request {request.method} {request.url}")

    client = make_client(handler)
    result = client.login("user@example.com", "Str0ng!Passw0rd")
    assert result.tokens is not None
    assert client.tokens.refresh_token == "refresh-1"

    profile = client.profile()
    assert profile.id == "user-1"
    assert profile.email == "user@example.com"
    assert client.tokens.refresh_token == "refresh-2"
    assert calls == ["POST /login", "GET /profile", "POST /refresh-token", "GET /profile"]


def test_profile_writes_and_sessions():
    seen: dict[str, dict] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        key = f"{request.method} {request.url.path}"
        if request.content:
            seen[key] = json.loads(request.content)
        if key == "PUT /profile":
            return json_response({"id": "user-1", "email": "user@example.com", "name": "New Name"})
        if key == "GET /profile/social-accounts":
            return json_response({"social_accounts": [{"id": "social-1", "provider": "google", "provider_user_id": "g-1"}]})
        if key == "GET /sessions":
            return json_response({"sessions": [{"id": "sess-1", "ip_address": "203.0.113.1", "is_current": True}]})
        if key == "GET /profile":
            return json_response({"id": "user-1", "email": "user@example.com"})
        return json_response({"message": "ok"})

    client = make_client(handler)
    client.set_tokens(Tokens(access_token="access-1", refresh_token="refresh-1"))

    user = client.update_profile(ProfileUpdate(name="New Name", locale="en-US"))
    assert user.name == "New Name"
    assert seen["PUT /profile"] == {"name": "New Name", "locale": "en-US"}
    client.update_email("new@example.com", "old-password")
    client.update_password("old-password", "new-password")
    client.set_password("initial-password")
    accounts = client.social_accounts()
    assert accounts[0].id == "social-1"
    client.unlink_social_account("social-1")
    sessions = client.sessions()
    assert sessions[0].is_current is True
    client.revoke_session("sess-1")
    client.revoke_all_sessions()
    client.delete_account("current-password")
    assert client.tokens is None
    assert seen["DELETE /profile"] == {"password": "current-password", "confirm_deletion": True}


def test_2fa_and_activity_export():
    def handler(request: httpx.Request) -> httpx.Response:
        path = request.url.path
        if path.endswith("/2fa/disable"):
            assert json.loads(request.content) == {"code": "123456"}
            return json_response({"message": "disabled"})
        if path.endswith("/2fa/email/enable"):
            return json_response({"recovery_codes": ["code-1"]})
        if path.endswith("/phone/status"):
            return json_response({"phone_number": "+12125551234", "verified": True})
        if path.endswith("/2fa/trusted-devices"):
            return json_response({"devices": [{"id": "device-1", "name": "Laptop"}]})
        if path.endswith("/activity-logs"):
            return json_response(
                {
                    "data": [{"id": "log-1", "event_type": "LOGIN", "details": {"method": "password"}}],
                    "pagination": {"page": 1, "limit": 5, "total_records": 1},
                }
            )
        if path.endswith("/activity-logs/event-types"):
            return json_response({"event_types": ["LOGIN", "LOGOUT"]})
        if path.endswith("/activity-logs/export"):
            fmt = request.url.params.get("format")
            if fmt == "csv":
                return httpx.Response(
                    200,
                    content=b"\xef\xbb\xbfid,event_type\nlog-1,LOGIN\n",
                    headers={"content-type": "text/csv", "x-export-truncated": "true"},
                )
            return json_response(
                {"data": [{"id": "log-1"}], "count": 1, "truncated": False, "exported_at": "2026-01-02T00:00:00Z"}
            )
        if path.endswith("/2fa/backup-email/verify"):
            assert request.url.params.get("token") == "verify-token"
            assert "Authorization" not in request.headers
            return json_response({"message": "verified"})
        return json_response({"message": "ok"})

    client = make_client(handler)
    client.set_tokens(Tokens(access_token="access-1", refresh_token="refresh-1"))
    client.disable_2fa("123456")
    assert client.enable_email_2fa() == ["code-1"]
    assert client.phone_status().verified is True
    assert client.trusted_devices()[0].name == "Laptop"
    page = client.activity_logs(page=1, limit=5, event_type="LOGIN")
    assert page.data[0].id == "log-1"
    assert page.pagination.total_records == 1
    assert client.activity_log_event_types() == ["LOGIN", "LOGOUT"]
    exported = client.export_activity_logs(format="json")
    assert exported.json is not None and exported.json.count == 1
    csv = client.export_activity_logs(format="csv")
    assert csv.truncated is True
    assert csv.csv.startswith("id,event_type")


def test_sso_and_webhook_helpers():
    def handler(request: httpx.Request) -> httpx.Response:
        if request.url.path.endswith("/providers"):
            return json_response({"providers": [{"id": "provider-1", "name": "Acme OIDC", "kind": "oidc"}], "sso_required": True})
        if request.url.path == "/auth/sso/exchange":
            assert request.headers.get("Cookie") == "org_sso_state_nonce=nonce-1"
            assert json.loads(request.content) == {"code": "sso-code-1"}
            return json_response({"access_token": "access-sso", "refresh_token": "refresh-sso"})
        raise AssertionError(f"unexpected request {request.url}")

    client = make_client(handler)
    providers = client.sso_providers()
    assert providers.sso_required and providers.providers[0].id == "provider-1"
    assert client.sso_start_url("provider-1", "https://app.example.com/cb") == (
        f"http://auth.test/auth/sso/{APP_ID}/provider-1/start?redirect_uri=https%3A%2F%2Fapp.example.com%2Fcb"
    )
    tokens = client.exchange_sso("sso-code-1", cookie="org_sso_state_nonce=nonce-1")
    assert tokens.refresh_token == "refresh-sso"
    assert sign_webhook_payload(SECRET, PAYLOAD) == SIGNATURE
    assert verify_webhook_signature(SECRET, PAYLOAD, SIGNATURE) is True
    assert verify_webhook_signature(SECRET, PAYLOAD + " ", SIGNATURE) is False
    assert verify_webhook_signature("", PAYLOAD, SIGNATURE) is False


def test_magic_link_and_passkeys():
    seen: dict[str, dict] = {}
    headers: dict[str, str | None] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        key = f"{request.method} {request.url.path}"
        headers[key] = request.headers.get("Authorization")
        if request.content:
            seen[key] = json.loads(request.content)
        if key == "POST /magic-link/request":
            return json_response({"message": "If an account exists with that email, a magic link has been sent."})
        if key == "POST /magic-link/verify":
            return json_response({"access_token": "access-magic", "refresh_token": "refresh-magic"})
        if key == "GET /passkeys":
            return json_response(
                {
                    "passkeys": [
                        {
                            "id": "pk-1",
                            "name": "Laptop",
                            "created_at": "2026-01-01T00:00:00Z",
                            "backup_eligible": True,
                            "backup_state": True,
                            "transports": ["internal"],
                        }
                    ]
                }
            )
        return json_response({"message": "ok"})

    client = make_client(handler)
    client.request_magic_link("user@example.com")
    assert seen["POST /magic-link/request"] == {"email": "user@example.com"}
    assert headers["POST /magic-link/request"] is None

    tokens = client.verify_magic_link("magic-token", app_id="00000000-0000-0000-0000-000000000009")
    assert tokens.access_token == "access-magic"
    assert seen["POST /magic-link/verify"] == {"token": "magic-token", "app_id": "00000000-0000-0000-0000-000000000009"}
    assert client.tokens is not None and client.tokens.refresh_token == "refresh-magic"

    passkeys = client.passkeys()
    assert len(passkeys) == 1 and passkeys[0].name == "Laptop" and passkeys[0].backup_eligible
    assert headers["GET /passkeys"] == "Bearer access-magic"
    client.rename_passkey("pk-1", "Work laptop")
    assert seen["PUT /passkeys/pk-1"] == {"name": "Work laptop"}
    client.delete_passkey("pk-1")
    with pytest.raises(ValueError):
        client.verify_magic_link("")
    with pytest.raises(ValueError):
        client.rename_passkey("", "name")
    with pytest.raises(ValueError):
        client.rename_passkey("pk-1", "")
    with pytest.raises(ValueError):
        client.delete_passkey("")


def test_oidc_id_token_verification():
    private_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    jwk = json.loads(jwt.algorithms.RSAAlgorithm.to_jwk(private_key.public_key()))
    jwk["kid"] = "kid-1"
    jwk["use"] = "sig"

    now = int(time.time())
    token = jwt.encode(
        {
            "sub": "user-1",
            "iss": "https://issuer.example",
            "aud": "client-1",
            "iat": now,
            "exp": now + 3600,
            "nonce": "nonce-1",
            "email": "user@example.com",
            "email_verified": True,
        },
        private_key,
        algorithm="RS256",
        headers={"kid": "kid-1"},
    )

    def handler(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/jwks":
            return json_response({"keys": [jwk]})
        raise AssertionError(f"unexpected request {request.url}")

    client = make_client(handler)
    config = OIDCConfiguration(
        issuer="https://issuer.example",
        authorization_endpoint="https://issuer.example/authorize",
        token_endpoint="https://issuer.example/token",
        userinfo_endpoint="https://issuer.example/userinfo",
        jwks_uri="https://issuer.example/jwks",
    )
    claims = client.verify_id_token(config, token, "client-1", nonce="nonce-1")
    assert claims.sub == "user-1"
    assert claims.email == "user@example.com"
    assert client.verify_id_token(config, token, "client-1", nonce="nonce-1").sub == "user-1"

    request = AuthorizationRequest(
        client_id="client-1",
        redirect_uri="https://app.example.com/callback",
        state="state-1",
        nonce="nonce-1",
        code_challenge=generate_pkce().challenge,
    )
    url = client.authorization_url(config, request)
    assert "response_type=code" in url and "code_challenge_method=S256" in url
