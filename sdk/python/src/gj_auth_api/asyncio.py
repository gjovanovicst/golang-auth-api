from __future__ import annotations

import asyncio as _asyncio
import time
from typing import Any, Mapping
from urllib.parse import quote, urlencode, urlparse

import httpx
import jwt

from .errors import ApiError
from .idtoken import IDTokenClaims, IdTokenError, decode_id_token, find_rsa_jwk
from .models import (
    ActivityLog,
    ActivityLogExportJSON,
    ActivityLogExportResult,
    ActivityLogPage,
    AuthorizationRequest,
    BackupEmailStatus,
    LoginResult,
    OIDCConfiguration,
    OIDCTokens,
    Passkey,
    PhoneStatus,
    ProfileUpdate,
    SSOProviderList,
    Session,
    SocialAccount,
    TOTPSetup,
    TrustedDevice,
    TwoFAChallenge,
    User,
)
from .tokens import MemoryTokenStore, TokenStore, Tokens, jwt_expiry

DEFAULT_TIMEOUT = 30.0
DEFAULT_RETRIES = 2
JWKS_TTL_SECONDS = 300
DEFAULT_USER_AGENT = "auth-api-python-sdk/0.1"


class AsyncAuthClient:
    """Asynchronous client for one Auth API deployment and one application."""

    def __init__(
        self,
        base_url: str,
        app_id: str,
        *,
        timeout: float = DEFAULT_TIMEOUT,
        transport: httpx.AsyncBaseTransport | None = None,
        token_store: TokenStore | None = None,
        user_agent: str = DEFAULT_USER_AGENT,
    ) -> None:
        parsed = urlparse(base_url)
        if not parsed.scheme or not parsed.netloc:
            raise ValueError(f"auth client: base URL must be absolute, got {base_url!r}")
        if not app_id:
            raise ValueError("auth client: app ID is required")
        self._base_url = base_url.rstrip("/")
        self._app_id = app_id
        self._user_agent = user_agent or DEFAULT_USER_AGENT
        self._http = httpx.AsyncClient(base_url=self._base_url, timeout=timeout, transport=transport)
        self._store: TokenStore = token_store or MemoryTokenStore()
        self._refresh_task: _asyncio.Task[Tokens] | None = None
        self._jwks_cache: dict[str, tuple[float, list[dict[str, Any]]]] = {}
        self._jwks_lock = _asyncio.Lock()

    @property
    def base_url(self) -> str:
        return self._base_url

    @property
    def app_id(self) -> str:
        return self._app_id

    @property
    def tokens(self) -> Tokens | None:
        return self._store.load()

    def set_tokens(self, tokens: Tokens) -> None:
        self._store.save(tokens)

    def clear_tokens(self) -> None:
        self._store.clear()

    async def aclose(self) -> None:
        await self._http.aclose()

    async def close(self) -> None:
        await self.aclose()

    async def __aenter__(self) -> AsyncAuthClient:
        return self

    async def __aexit__(self, *_: object) -> None:
        await self.aclose()

    # ------------------------------------------------------------------
    # Transport helpers
    # ------------------------------------------------------------------

    async def _send(
        self,
        method: str,
        path: str,
        *,
        json_body: Any = None,
        params: Mapping[str, Any] | None = None,
        form: Mapping[str, Any] | None = None,
        bearer: str | None = None,
        skip_app_id: bool = False,
        extra_headers: Mapping[str, str] | None = None,
        idempotent: bool = False,
    ) -> httpx.Response:
        headers = {
            "Accept": "application/json",
            "User-Agent": self._user_agent,
        }
        if not skip_app_id:
            headers["X-App-ID"] = self._app_id
        if bearer:
            headers["Authorization"] = f"Bearer {bearer}"
        if extra_headers:
            headers.update(extra_headers)

        for attempt in range(3):
            response = await self._http.request(
                method,
                path,
                json=json_body,
                params=params,
                data=form,
                headers=headers,
            )
            if response.is_success:
                return response
            if idempotent and method.upper() == "GET" and attempt < DEFAULT_RETRIES and _retryable(response.status_code):
                await _sleep_backoff(attempt, response.headers.get("Retry-After"))
                continue
            raise _api_error(response)
        raise AssertionError("unreachable")

    async def _auth_response(self, method: str, path: str, **kwargs: Any) -> httpx.Response:
        stored = self._store.load()
        try:
            return await self._send(method, path, bearer=stored.access_token if stored else None, **kwargs)
        except ApiError as error:
            if error.status_code != 401 or not stored or not stored.refresh_token or path == "/refresh-token":
                raise
            await self.refresh()
            fresh = self._store.load()
            return await self._send(method, path, bearer=fresh.access_token if fresh else None, **kwargs)

    @staticmethod
    def _parse_json(response: httpx.Response) -> dict[str, Any]:
        if not response.content:
            return {}
        payload = response.json()
        return payload if isinstance(payload, dict) else {"data": payload}

    @staticmethod
    def _tokens_from(payload: Mapping[str, Any], fallback_refresh: str = "") -> Tokens:
        access = str(payload.get("access_token", ""))
        return Tokens(
            access_token=access,
            refresh_token=str(payload.get("refresh_token") or fallback_refresh),
            expires_at=jwt_expiry(access),
        )

    # ------------------------------------------------------------------
    # Authentication
    # ------------------------------------------------------------------

    async def register(self, email: str, password: str) -> None:
        await self._send("POST", "/register", json_body={"email": email, "password": password})

    async def verify_email(self, token: str) -> None:
        await self._send("GET", "/verify-email", params={"token": token}, idempotent=True)

    async def resend_verification(self, email: str) -> None:
        await self._send("POST", "/resend-verification", json_body={"email": email})

    async def forgot_password(self, email: str) -> None:
        await self._send("POST", "/forgot-password", json_body={"email": email})

    async def reset_password(self, token: str, new_password: str) -> None:
        await self._send("POST", "/reset-password", json_body={"token": token, "new_password": new_password})

    async def request_magic_link(self, email: str) -> None:
        await self._send("POST", "/magic-link/request", json_body={"email": email})

    async def verify_magic_link(self, token: str, app_id: str | None = None) -> Tokens:
        if not token:
            raise ValueError("auth client: magic-link token is required")
        body: dict[str, str] = {"token": token}
        if app_id:
            body["app_id"] = app_id
        response = await self._send("POST", "/magic-link/verify", json_body=body)
        tokens = self._tokens_from(self._parse_json(response))
        if not tokens.access_token:
            raise RuntimeError("auth client: magic-link response carried no access token")
        self._store.save(tokens)
        return tokens

    async def login(self, email: str, password: str) -> LoginResult:
        response = await self._send("POST", "/login", json_body={"email": email, "password": password})
        payload = self._parse_json(response)
        if response.status_code == 202 or payload.get("requires_2fa"):
            return LoginResult(
                challenge=TwoFAChallenge(
                    temp_token=str(payload.get("temp_token", "")),
                    method=str(payload.get("method", "")),
                    sms_recovery_available=bool(payload.get("sms_recovery_available", False)),
                )
            )
        tokens = self._tokens_from(payload)
        if not tokens.access_token:
            raise RuntimeError("auth client: login response carried no access token")
        self._store.save(tokens)
        return LoginResult(tokens=tokens)

    async def verify_2fa_login(self, temp_token: str, code: str) -> Tokens:
        response = await self._send(
            "POST",
            "/2fa/login-verify",
            json_body={"temp_token": temp_token, "code": code},
        )
        tokens = self._tokens_from(self._parse_json(response))
        if not tokens.access_token:
            raise RuntimeError("auth client: 2FA response carried no access token")
        self._store.save(tokens)
        return tokens

    async def refresh(self) -> Tokens:
        if self._refresh_task is None or self._refresh_task.done():
            self._refresh_task = _asyncio.create_task(self._perform_refresh())
        return await self._refresh_task

    async def _perform_refresh(self) -> Tokens:
        stored = self._store.load()
        if not stored or not stored.refresh_token:
            raise RuntimeError("auth client: no refresh token")
        response = await self._send(
            "POST",
            "/refresh-token",
            json_body={"refresh_token": stored.refresh_token},
        )
        tokens = self._tokens_from(self._parse_json(response), stored.refresh_token)
        self._store.save(tokens)
        return tokens

    async def logout(self) -> None:
        stored = self._store.load()
        if not stored or not stored.access_token:
            raise RuntimeError("auth client: not logged in")
        await self._auth_response(
            "POST",
            "/logout",
            json_body={
                "access_token": stored.access_token,
                "refresh_token": stored.refresh_token,
            },
        )
        self._store.clear()

    # ------------------------------------------------------------------
    # Profile and self-service
    # ------------------------------------------------------------------

    async def profile(self) -> User:
        return User.from_dict(self._parse_json(await self._auth_response("GET", "/profile", idempotent=True)))

    async def update_profile(self, update: ProfileUpdate | Mapping[str, Any]) -> User:
        payload = update.to_payload() if isinstance(update, ProfileUpdate) else {
            key: value for key, value in update.items() if value is not None
        }
        response = await self._auth_response("PUT", "/profile", json_body=payload)
        return User.from_dict(self._parse_json(response))

    async def update_email(self, email: str, password: str) -> None:
        await self._auth_response("PUT", "/profile/email", json_body={"email": email, "password": password})

    async def update_password(self, current_password: str, new_password: str) -> None:
        await self._auth_response(
            "PUT",
            "/profile/password",
            json_body={"current_password": current_password, "new_password": new_password},
        )

    async def set_password(self, new_password: str) -> None:
        await self._auth_response("POST", "/profile/set-password", json_body={"new_password": new_password})

    async def delete_account(self, password: str = "") -> None:
        await self._auth_response(
            "DELETE",
            "/profile",
            json_body={"password": password, "confirm_deletion": True},
        )
        self._store.clear()

    async def social_accounts(self) -> list[SocialAccount]:
        payload = self._parse_json(
            await self._auth_response("GET", "/profile/social-accounts", idempotent=True)
        )
        return [
            SocialAccount.from_dict(item)
            for item in payload.get("social_accounts", [])
            if isinstance(item, dict)
        ]

    async def unlink_social_account(self, account_id: str) -> None:
        if not account_id:
            raise ValueError("auth client: social account ID is required")
        await self._auth_response("DELETE", f"/profile/social-accounts/{quote(account_id, safe='')}")

    async def sessions(self) -> list[Session]:
        payload = self._parse_json(await self._auth_response("GET", "/sessions", idempotent=True))
        return [
            Session(**{key: value for key, value in item.items() if key in Session.__dataclass_fields__})
            for item in payload.get("sessions", [])
            if isinstance(item, dict)
        ]

    async def revoke_session(self, session_id: str) -> None:
        if not session_id:
            raise ValueError("auth client: session ID is required")
        await self._auth_response("DELETE", f"/sessions/{quote(session_id, safe='')}")

    async def revoke_all_sessions(self) -> None:
        await self._auth_response("DELETE", "/sessions")

    # ------------------------------------------------------------------
    # TOTP and 2FA settings
    # ------------------------------------------------------------------

    async def passkeys(self) -> list[Passkey]:
        response = await self._auth_response("GET", "/passkeys", idempotent=True)
        payload = self._parse_json(response)
        return [Passkey.from_dict(item) for item in payload.get("passkeys", []) if isinstance(item, dict)]

    async def rename_passkey(self, passkey_id: str, name: str) -> None:
        if not passkey_id:
            raise ValueError("auth client: passkey ID is required")
        if not name:
            raise ValueError("auth client: passkey name is required")
        await self._auth_response("PUT", f"/passkeys/{passkey_id}", json_body={"name": name})

    async def delete_passkey(self, passkey_id: str) -> None:
        if not passkey_id:
            raise ValueError("auth client: passkey ID is required")
        await self._auth_response("DELETE", f"/passkeys/{passkey_id}")

    async def generate_totp(self) -> TOTPSetup:
        payload = self._parse_json(await self._auth_response("POST", "/2fa/generate"))
        return TOTPSetup(
            secret=str(payload.get("secret", "")),
            qr_code_url=str(payload.get("qr_code_url", "")),
        )

    async def verify_totp_setup(self, code: str) -> None:
        await self._auth_response("POST", "/2fa/verify-setup", json_body={"code": code})

    async def enable_2fa(self) -> list[str]:
        payload = self._parse_json(await self._auth_response("POST", "/2fa/enable"))
        return [str(code) for code in payload.get("recovery_codes", [])]

    async def disable_2fa(self, code: str) -> None:
        if not code:
            raise ValueError("auth client: current 2FA verification code is required")
        await self._auth_response("POST", "/2fa/disable", json_body={"code": code})

    async def generate_recovery_codes(self, code: str) -> list[str]:
        if not code:
            raise ValueError("auth client: 2FA verification code is required")
        payload = self._parse_json(await self._auth_response("POST", "/2fa/recovery-codes", json_body={"code": code}))
        return [str(item) for item in payload.get("recovery_codes", [])]

    async def _enable_2fa_method(self, path: str) -> list[str]:
        payload = self._parse_json(await self._auth_response("POST", path))
        return [str(item) for item in payload.get("recovery_codes", [])]

    async def enable_email_2fa(self) -> list[str]:
        return await self._enable_2fa_method("/2fa/email/enable")

    async def enable_sms_2fa(self) -> list[str]:
        return await self._enable_2fa_method("/2fa/sms/enable")

    async def enable_backup_email_2fa(self) -> list[str]:
        return await self._enable_2fa_method("/2fa/backup-email/enable")

    async def disable_backup_email_2fa(self) -> None:
        await self._auth_response("POST", "/2fa/backup-email/disable")

    async def add_backup_email(self, email: str) -> None:
        if not email:
            raise ValueError("auth client: backup email is required")
        await self._auth_response("POST", "/2fa/backup-email", json_body={"backup_email": email})

    async def verify_backup_email(self, token: str) -> None:
        if not token:
            raise ValueError("auth client: backup email verification token is required")
        await self._send("GET", "/2fa/backup-email/verify", params={"token": token}, idempotent=True)

    async def remove_backup_email(self) -> None:
        await self._auth_response("DELETE", "/2fa/backup-email")

    async def backup_email_status(self) -> BackupEmailStatus:
        return BackupEmailStatus(
            **{
                key: value
                for key, value in self._parse_json(
                    await self._auth_response("GET", "/2fa/backup-email/status", idempotent=True)
                ).items()
                if key in BackupEmailStatus.__dataclass_fields__
            }
        )

    async def add_phone(self, phone_number: str) -> None:
        if not phone_number:
            raise ValueError("auth client: phone number is required")
        await self._auth_response("POST", "/phone", json_body={"phone_number": phone_number})

    async def verify_phone(self, code: str) -> None:
        if not code:
            raise ValueError("auth client: phone verification code is required")
        await self._auth_response("POST", "/phone/verify", json_body={"code": code})

    async def remove_phone(self) -> None:
        await self._auth_response("DELETE", "/phone")

    async def phone_status(self) -> PhoneStatus:
        return PhoneStatus(
            **{
                key: value
                for key, value in self._parse_json(
                    await self._auth_response("GET", "/phone/status", idempotent=True)
                ).items()
                if key in PhoneStatus.__dataclass_fields__
            }
        )

    async def trusted_devices(self) -> list[TrustedDevice]:
        payload = self._parse_json(
            await self._auth_response("GET", "/2fa/trusted-devices", idempotent=True)
        )
        return [
            TrustedDevice(**{key: value for key, value in item.items() if key in TrustedDevice.__dataclass_fields__})
            for item in payload.get("devices", [])
            if isinstance(item, dict)
        ]

    async def revoke_trusted_device(self, device_id: str) -> None:
        if not device_id:
            raise ValueError("auth client: trusted device ID is required")
        await self._auth_response("DELETE", f"/2fa/trusted-devices/{quote(device_id, safe='')}")

    async def revoke_all_trusted_devices(self) -> None:
        await self._auth_response("DELETE", "/2fa/trusted-devices")

    # ------------------------------------------------------------------
    # Activity logs
    # ------------------------------------------------------------------

    async def activity_logs(
        self,
        *,
        page: int | None = None,
        limit: int | None = None,
        event_type: str | None = None,
        start_date: str | None = None,
        end_date: str | None = None,
    ) -> ActivityLogPage:
        params = _query_params(
            page=page,
            limit=limit,
            event_type=event_type,
            start_date=start_date,
            end_date=end_date,
        )
        payload = self._parse_json(
            await self._auth_response("GET", "/activity-logs", params=params, idempotent=True)
        )
        return ActivityLogPage.from_dict(payload)

    async def activity_log(self, log_id: str) -> ActivityLog:
        if not log_id:
            raise ValueError("auth client: activity-log ID is required")
        payload = self._parse_json(
            await self._auth_response(
                "GET",
                f"/activity-logs/{quote(log_id, safe='')}",
                idempotent=True,
            )
        )
        return ActivityLog(**{key: value for key, value in payload.items() if key in ActivityLog.__dataclass_fields__})

    async def activity_log_event_types(self) -> list[str]:
        payload = self._parse_json(
            await self._auth_response("GET", "/activity-logs/event-types", idempotent=True)
        )
        return [str(item) for item in payload.get("event_types", [])]

    async def export_activity_logs(
        self,
        *,
        format: str = "json",
        event_type: str | None = None,
        start_date: str | None = None,
        end_date: str | None = None,
    ) -> ActivityLogExportResult:
        format = (format or "json").lower()
        if format not in {"json", "csv"}:
            raise ValueError("auth client: activity-log export format must be json or csv")
        params = _query_params(
            format=format,
            event_type=event_type,
            start_date=start_date,
            end_date=end_date,
        )
        response = await self._auth_response("GET", "/activity-logs/export", params=params, idempotent=True)
        truncated = response.headers.get("X-Export-Truncated", "").lower() == "true"
        content_type = response.headers.get("Content-Type", "")
        if format == "csv":
            return ActivityLogExportResult(
                format="csv",
                truncated=truncated,
                content_type=content_type,
                csv=response.content.decode("utf-8-sig"),
            )
        payload = response.json()
        exported = ActivityLogExportJSON.from_dict(payload)
        return ActivityLogExportResult(
            format="json",
            truncated=truncated or exported.truncated,
            content_type=content_type,
            json=exported,
        )

    # ------------------------------------------------------------------
    # Enterprise SSO
    # ------------------------------------------------------------------

    async def sso_providers(self) -> SSOProviderList:
        payload = self._parse_json(
            await self._send(
                "GET",
                f"/auth/sso/{quote(self._app_id, safe='')}/providers",
                idempotent=True,
            )
        )
        return SSOProviderList.from_dict(payload)

    def sso_start_url(self, provider_id: str, redirect_uri: str | None = None) -> str:
        if not provider_id:
            raise ValueError("auth client: SSO provider ID is required")
        url = (
            f"{self._base_url}/auth/sso/{quote(self._app_id, safe='')}/"
            f"{quote(provider_id, safe='')}/start"
        )
        if redirect_uri:
            url += "?" + urlencode({"redirect_uri": redirect_uri})
        return url

    async def exchange_sso(self, code: str, cookie: str | None = None) -> Tokens:
        if not code:
            raise ValueError("auth client: SSO code is required")
        extra = {"Cookie": cookie} if cookie else None
        response = await self._send(
            "POST",
            "/auth/sso/exchange",
            json_body={"code": code},
            extra_headers=extra,
        )
        tokens = self._tokens_from(self._parse_json(response))
        if not tokens.access_token:
            raise RuntimeError("auth client: SSO exchange response carried no access token")
        self._store.save(tokens)
        return tokens

    # ------------------------------------------------------------------
    # OIDC relying party
    # ------------------------------------------------------------------

    async def oidc_discovery(self) -> OIDCConfiguration:
        payload = self._parse_json(
            await self._send(
                "GET",
                f"/oidc/{quote(self._app_id, safe='')}/.well-known/openid-configuration",
                skip_app_id=True,
                idempotent=True,
            )
        )
        return OIDCConfiguration(
            **{key: value for key, value in payload.items() if key in OIDCConfiguration.__dataclass_fields__}
        )

    def authorization_url(self, config: OIDCConfiguration, request: AuthorizationRequest) -> str:
        params: dict[str, str] = {
            "response_type": "code",
            "client_id": request.client_id,
            "redirect_uri": request.redirect_uri,
            "scope": " ".join(request.scopes or ["openid", "profile", "email"]),
        }
        if request.state:
            params["state"] = request.state
        if request.nonce:
            params["nonce"] = request.nonce
        if request.code_challenge:
            params["code_challenge"] = request.code_challenge
            params["code_challenge_method"] = "S256"
        if request.prompt:
            params["prompt"] = request.prompt
        if request.login_hint:
            params["login_hint"] = request.login_hint
        return config.authorization_endpoint + ("&" if "?" in config.authorization_endpoint else "?") + urlencode(params)

    async def exchange_code(
        self,
        config: OIDCConfiguration,
        code: str,
        redirect_uri: str,
        client_id: str,
        client_secret: str | None = None,
        code_verifier: str | None = None,
    ) -> OIDCTokens:
        form: dict[str, str] = {
            "grant_type": "authorization_code",
            "code": code,
            "redirect_uri": redirect_uri,
            "client_id": client_id,
        }
        if client_secret:
            form["client_secret"] = client_secret
        if code_verifier:
            form["code_verifier"] = code_verifier
        payload = self._parse_json(
            await self._send("POST", config.token_endpoint, form=form, skip_app_id=True)
        )
        return OIDCTokens(
            **{key: value for key, value in payload.items() if key in OIDCTokens.__dataclass_fields__}
        )

    async def userinfo(self, config: OIDCConfiguration, access_token: str) -> dict[str, Any]:
        return self._parse_json(
            await self._send(
                "GET",
                config.userinfo_endpoint,
                bearer=access_token,
                skip_app_id=True,
                idempotent=True,
            )
        )

    async def _fetch_jwks(self, config: OIDCConfiguration, *, force: bool = False) -> list[dict[str, Any]]:
        async with self._jwks_lock:
            cached = self._jwks_cache.get(config.jwks_uri)
            if cached and not force and time.monotonic() - cached[0] < JWKS_TTL_SECONDS:
                return cached[1]
            payload = self._parse_json(
                await self._send("GET", config.jwks_uri, skip_app_id=True, idempotent=True)
            )
            keys = [item for item in payload.get("keys", []) if isinstance(item, dict)]
            self._jwks_cache[config.jwks_uri] = (time.monotonic(), keys)
            return keys

    async def jwks(self, config: OIDCConfiguration) -> list[dict[str, Any]]:
        return await self._fetch_jwks(config)

    async def verify_id_token(
        self,
        config: OIDCConfiguration,
        raw_token: str,
        client_id: str,
        *,
        nonce: str | None = None,
        leeway: int = 30,
    ) -> IDTokenClaims:
        try:
            header = jwt.get_unverified_header(raw_token)
        except jwt.PyJWTError as exc:
            raise IdTokenError("malformed", f"ID token header is malformed: {exc}") from exc
        if header.get("alg") != "RS256":
            raise IdTokenError("malformed", f"unsupported algorithm {header.get('alg') or '(missing)'}")
        kid = header.get("kid")
        key = find_rsa_jwk(await self.jwks(config), kid)
        if key is None:
            key = find_rsa_jwk(await self._fetch_jwks(config, force=True), kid)
        if key is None:
            raise IdTokenError("key_not_found", f"no signing key for kid {kid or '(missing)'}")
        return decode_id_token(
            raw_token,
            key,
            issuer=config.issuer,
            audience=client_id,
            nonce=nonce,
            leeway=leeway,
        )


def _query_params(**values: Any) -> dict[str, Any]:
    return {key: value for key, value in values.items() if value is not None and value != ""}


def _retryable(status_code: int) -> bool:
    return status_code == 429 or 500 <= status_code <= 599


async def _sleep_backoff(attempt: int, retry_after: str | None) -> None:
    delay = float(2**attempt)
    if retry_after:
        try:
            delay = max(0.0, float(retry_after))
        except ValueError:
            pass
    await _asyncio.sleep(min(delay, 30.0))


def _api_error(response: httpx.Response) -> ApiError:
    raw = response.content
    body: Any = None
    message = response.reason_phrase or f"HTTP {response.status_code}"
    try:
        parsed = response.json()
        body = parsed
        if isinstance(parsed, dict):
            value = parsed.get("error") or parsed.get("message")
            if value:
                message = str(value)
    except ValueError:
        text = raw.decode("utf-8", errors="replace").strip()
        if text:
            message = text
    return ApiError(
        response.status_code,
        message,
        body=body,
        request_id=response.headers.get("X-Request-ID"),
        raw=raw,
    )
