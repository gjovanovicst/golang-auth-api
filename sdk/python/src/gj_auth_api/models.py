from __future__ import annotations

from dataclasses import dataclass, field, fields
from typing import Any, TypeVar

from .tokens import Tokens

T = TypeVar("T")


def _from_dict(cls: type[T], payload: dict[str, Any] | None) -> T:
    if payload is None:
        raise ValueError(f"cannot build {cls.__name__} from null")
    names = {item.name for item in fields(cls)}
    return cls(**{key: value for key, value in payload.items() if key in names})


@dataclass
class TwoFAChallenge:
    temp_token: str = ""
    method: str = ""
    sms_recovery_available: bool = False


@dataclass
class LoginResult:
    tokens: Tokens | None = None
    challenge: TwoFAChallenge | None = None


@dataclass
class TOTPSetup:
    secret: str = ""
    qr_code_url: str = ""


@dataclass
class SocialAccount:
    id: str
    provider: str = ""
    provider_user_id: str = ""
    email: str = ""
    name: str = ""
    first_name: str = ""
    last_name: str = ""
    profile_picture: str = ""
    username: str = ""
    locale: str = ""
    created_at: str = ""
    updated_at: str = ""

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> SocialAccount:
        return _from_dict(cls, payload)


@dataclass
class User:
    id: str
    email: str
    email_verified: bool = False
    name: str = ""
    first_name: str = ""
    last_name: str = ""
    profile_picture: str = ""
    locale: str = ""
    two_fa_enabled: bool = False
    two_fa_method: str = ""
    has_password: bool = False
    roles: list[str] = field(default_factory=list)
    created_at: str = ""
    updated_at: str = ""
    social_accounts: list[SocialAccount] = field(default_factory=list)

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> User:
        data = dict(payload)
        accounts = data.get("social_accounts")
        if isinstance(accounts, list):
            data["social_accounts"] = [SocialAccount.from_dict(item) for item in accounts if isinstance(item, dict)]
        return _from_dict(cls, data)


@dataclass
class ProfileUpdate:
    name: str | None = None
    first_name: str | None = None
    last_name: str | None = None
    profile_picture: str | None = None
    locale: str | None = None

    def to_payload(self) -> dict[str, str]:
        return {key: value for key, value in self.__dict__.items() if value is not None}


@dataclass
class Session:
    id: str
    ip_address: str = ""
    user_agent: str = ""
    created_at: str = ""
    last_active: str = ""
    is_current: bool = False


@dataclass
class BackupEmailStatus:
    backup_email: str = ""
    verified: bool = False
    pending_email: str = ""


@dataclass
class PhoneStatus:
    phone_number: str = ""
    verified: bool = False


@dataclass
class Passkey:
    id: str
    name: str = ""
    created_at: str = ""
    last_used_at: str = ""
    backup_eligible: bool = False
    backup_state: bool = False
    transports: list[str] = field(default_factory=list)

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> Passkey:
        return _from_dict(cls, payload)


@dataclass
class TrustedDevice:
    id: str
    name: str = ""
    user_agent: str = ""
    ip_address: str = ""
    last_used_at: str = ""
    expires_at: str = ""
    created_at: str = ""


@dataclass
class ActivityLog:
    id: str
    user_id: str = ""
    organization_id: str = ""
    event_type: str = ""
    timestamp: str = ""
    ip_address: str = ""
    user_agent: str = ""
    details: Any = None
    is_anomaly: bool = False
    severity: str = ""


@dataclass
class Pagination:
    page: int = 0
    limit: int = 0
    total_records: int = 0
    total_pages: int = 0
    has_next: bool = False
    has_previous: bool = False


@dataclass
class ActivityLogPage:
    data: list[ActivityLog] = field(default_factory=list)
    pagination: Pagination = field(default_factory=Pagination)

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> ActivityLogPage:
        return cls(
            data=[_from_dict(ActivityLog, item) for item in payload.get("data", []) if isinstance(item, dict)],
            pagination=_from_dict(Pagination, payload.get("pagination") or {}),
        )


@dataclass
class ActivityLogExportJSON:
    data: list[ActivityLog] = field(default_factory=list)
    count: int = 0
    truncated: bool = False
    exported_at: str = ""

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> ActivityLogExportJSON:
        return cls(
            data=[_from_dict(ActivityLog, item) for item in payload.get("data", []) if isinstance(item, dict)],
            count=int(payload.get("count", 0)),
            truncated=bool(payload.get("truncated", False)),
            exported_at=str(payload.get("exported_at", "")),
        )


@dataclass
class ActivityLogExportResult:
    format: str
    truncated: bool
    content_type: str = ""
    json: ActivityLogExportJSON | None = None
    csv: str | None = None


@dataclass
class SSOProvider:
    id: str
    name: str = ""
    kind: str = ""


@dataclass
class SSOProviderList:
    providers: list[SSOProvider] = field(default_factory=list)
    sso_required: bool = False

    @classmethod
    def from_dict(cls, payload: dict[str, Any]) -> SSOProviderList:
        return cls(
            providers=[_from_dict(SSOProvider, item) for item in payload.get("providers", []) if isinstance(item, dict)],
            sso_required=bool(payload.get("sso_required", False)),
        )


@dataclass
class OIDCConfiguration:
    issuer: str = ""
    authorization_endpoint: str = ""
    token_endpoint: str = ""
    userinfo_endpoint: str = ""
    jwks_uri: str = ""
    end_session_endpoint: str = ""
    scopes_supported: list[str] = field(default_factory=list)
    response_types_supported: list[str] = field(default_factory=list)
    code_challenge_methods_supported: list[str] = field(default_factory=list)


@dataclass
class OIDCTokens:
    access_token: str = ""
    refresh_token: str = ""
    id_token: str = ""
    token_type: str = ""
    expires_in: int = 0
    scope: str = ""


@dataclass
class AuthorizationRequest:
    client_id: str
    redirect_uri: str
    scopes: list[str] | None = None
    state: str | None = None
    nonce: str | None = None
    code_challenge: str | None = None
    prompt: str | None = None
    login_hint: str | None = None
