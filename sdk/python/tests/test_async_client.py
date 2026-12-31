from __future__ import annotations

import asyncio
import json
import time

import httpx
import jwt
import pytest
from cryptography.hazmat.primitives.asymmetric import rsa

from gj_auth_api import AsyncAuthClient, OIDCConfiguration, Tokens


APP_ID = "00000000-0000-0000-0000-000000000001"


def make_async_client(handler) -> AsyncAuthClient:
    transport = httpx.MockTransport(handler)
    return AsyncAuthClient("http://auth.test", APP_ID, transport=transport)


@pytest.mark.asyncio
async def test_async_login_refresh_profile_and_logout():
    calls: list[tuple[str, str, str | None]] = []

    async def handler(request: httpx.Request) -> httpx.Response:
        calls.append((request.method, request.url.path, request.headers.get("Authorization")))
        if request.method == "POST" and request.url.path == "/login":
            body = json.loads(request.content)
            assert body == {"email": "user@example.com", "password": "Str0ng!Passw0rd"}
            return httpx.Response(200, json={"access_token": "access-1", "refresh_token": "refresh-1"})
        if request.method == "GET" and request.url.path == "/profile":
            assert request.headers.get("Authorization") == "Bearer access-1"
            return httpx.Response(200, json={"id": "user-1", "email": "user@example.com"})
        if request.method == "POST" and request.url.path == "/refresh-token":
            return httpx.Response(200, json={"access_token": "access-2", "refresh_token": "refresh-2"})
        if request.method == "POST" and request.url.path == "/logout":
            assert request.headers.get("Authorization") == "Bearer access-2"
            return httpx.Response(200, json={"message": "ok"})
        raise AssertionError(f"unexpected request {request.method} {request.url}")

    client = make_async_client(handler)
    async with client:
        login = await client.login("user@example.com", "Str0ng!Passw0rd")
        assert login.tokens is not None and login.tokens.access_token == "access-1"
        assert (await client.profile()).email == "user@example.com"
        refreshed = await client.refresh()
        assert refreshed.access_token == "access-2"
        await client.logout()

    assert client.tokens is None
    assert calls[:2] == [
        ("POST", "/login", None),
        ("GET", "/profile", "Bearer access-1"),
    ]


@pytest.mark.asyncio
async def test_async_refresh_coalesces_concurrent_callers():
    refresh_calls = 0

    async def handler(request: httpx.Request) -> httpx.Response:
        nonlocal refresh_calls
        assert request.url.path == "/refresh-token"
        refresh_calls += 1
        await asyncio.sleep(0.05)
        return httpx.Response(200, json={"access_token": "access-new", "refresh_token": "refresh-new"})

    client = make_async_client(handler)
    client.set_tokens(Tokens(access_token="old", refresh_token="refresh-old"))
    results = await asyncio.gather(*(client.refresh() for _ in range(5)))
    assert refresh_calls == 1
    assert all(tokens.access_token == "access-new" for tokens in results)
    assert client.tokens is not None and client.tokens.refresh_token == "refresh-new"
    await client.aclose()


@pytest.mark.asyncio
async def test_async_oidc_jwks_verification():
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

    async def handler(request: httpx.Request) -> httpx.Response:
        assert request.url.path == "/jwks"
        assert "X-App-ID" not in request.headers
        return httpx.Response(200, json={"keys": [jwk]})

    client = make_async_client(handler)
    config = OIDCConfiguration(
        issuer="https://issuer.example",
        authorization_endpoint="https://issuer.example/authorize",
        token_endpoint="https://issuer.example/token",
        userinfo_endpoint="https://issuer.example/userinfo",
        jwks_uri="https://issuer.example/jwks",
    )
    claims = await client.verify_id_token(config, token, "client-1", nonce="nonce-1")
    assert claims.sub == "user-1"
    assert claims.email == "user@example.com"
    await client.aclose()
