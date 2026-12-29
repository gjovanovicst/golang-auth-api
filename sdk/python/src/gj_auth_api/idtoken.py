from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any

import jwt


class IdTokenError(Exception):
    """ID token verification failure with a stable machine-readable code."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(message)
        self.code = code


@dataclass
class IDTokenClaims:
    sub: str = ""
    iss: str = ""
    aud: str | list[str] = ""
    exp: int = 0
    iat: int = 0
    email: str | None = None
    email_verified: bool | None = None
    name: str | None = None
    nonce: str | None = None
    auth_time: int | None = None
    raw: dict[str, Any] = field(default_factory=dict)

    def __getitem__(self, key: str) -> Any:
        return self.raw[key]

    def get(self, key: str, default: Any = None) -> Any:
        return self.raw.get(key, default)


def find_rsa_jwk(keys: list[dict[str, Any]], kid: str | None) -> dict[str, Any] | None:
    for key in keys:
        if key.get("kty") != "RSA":
            continue
        if not kid or key.get("kid") == kid:
            return key
    return None


def decode_id_token(
    raw_token: str,
    jwk_data: dict[str, Any],
    *,
    issuer: str,
    audience: str,
    nonce: str | None = None,
    leeway: int = 30,
) -> IDTokenClaims:
    try:
        header = jwt.get_unverified_header(raw_token)
    except jwt.PyJWTError as exc:
        raise IdTokenError("malformed", f"ID token header is malformed: {exc}") from exc
    if header.get("alg") != "RS256":
        raise IdTokenError("malformed", f"unsupported algorithm {header.get('alg') or '(missing)'}")

    try:
        key = jwt.PyJWK(jwk_data).key
    except jwt.PyJWTError as exc:
        raise IdTokenError("key_not_found", f"signing key is not usable: {exc}") from exc

    try:
        claims = jwt.decode(
            raw_token,
            key,
            algorithms=["RS256"],
            audience=audience,
            issuer=issuer,
            leeway=leeway,
            options={"require": ["exp", "iat", "iss", "aud"]},
        )
    except jwt.ExpiredSignatureError as exc:
        raise IdTokenError("expired", "ID token is expired") from exc
    except jwt.ImmatureSignatureError as exc:
        raise IdTokenError("not_yet_valid", "ID token is not yet valid") from exc
    except jwt.InvalidAudienceError as exc:
        raise IdTokenError("audience", "ID token audience is invalid") from exc
    except jwt.InvalidIssuerError as exc:
        raise IdTokenError("issuer", "ID token issuer is invalid") from exc
    except jwt.InvalidSignatureError as exc:
        raise IdTokenError("signature", "ID token signature is invalid") from exc
    except jwt.PyJWTError as exc:
        raise IdTokenError("malformed", f"ID token is malformed: {exc}") from exc

    if nonce is not None and claims.get("nonce") != nonce:
        raise IdTokenError("nonce", "ID token nonce does not match")

    return IDTokenClaims(
        sub=str(claims.get("sub", "")),
        iss=str(claims.get("iss", "")),
        aud=claims.get("aud", ""),
        exp=int(claims.get("exp", 0)),
        iat=int(claims.get("iat", 0)),
        email=claims.get("email"),
        email_verified=claims.get("email_verified"),
        name=claims.get("name"),
        nonce=claims.get("nonce"),
        auth_time=claims.get("auth_time"),
        raw=claims,
    )
