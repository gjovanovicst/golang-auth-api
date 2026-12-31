"""Python client for the Auth API."""

from .asyncio import AsyncAuthClient
from .client import AuthClient
from .errors import ApiError
from .idtoken import IDTokenClaims, IdTokenError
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
    Pagination,
    Passkey,
    PhoneStatus,
    ProfileUpdate,
    Session,
    SocialAccount,
    SSOProvider,
    SSOProviderList,
    TOTPSetup,
    TrustedDevice,
    TwoFAChallenge,
    User,
)
from .pkce import PKCEChallenge, generate_pkce, random_state
from .tokens import MemoryTokenStore, TokenStore, Tokens
from .webhook import (
    WEBHOOK_SIGNATURE_HEADER,
    WEBHOOK_SIGNATURE_PREFIX,
    sign_webhook_payload,
    verify_webhook_signature,
)

__all__ = [
    "ActivityLog",
    "ActivityLogExportJSON",
    "ActivityLogExportResult",
    "ActivityLogPage",
    "ApiError",
    "AsyncAuthClient",
    "AuthClient",
    "AuthorizationRequest",
    "BackupEmailStatus",
    "IDTokenClaims",
    "IdTokenError",
    "LoginResult",
    "MemoryTokenStore",
    "OIDCConfiguration",
    "OIDCTokens",
    "PKCEChallenge",
    "Pagination",
    "Passkey",
    "PhoneStatus",
    "ProfileUpdate",
    "SSOProvider",
    "SSOProviderList",
    "Session",
    "SocialAccount",
    "TOTPSetup",
    "TokenStore",
    "Tokens",
    "TrustedDevice",
    "TwoFAChallenge",
    "User",
    "WEBHOOK_SIGNATURE_HEADER",
    "WEBHOOK_SIGNATURE_PREFIX",
    "generate_pkce",
    "random_state",
    "sign_webhook_payload",
    "verify_webhook_signature",
]
