from __future__ import annotations

import base64
import json
import threading
import time
from dataclasses import dataclass
from typing import Optional, Protocol


@dataclass
class Tokens:
    access_token: str
    refresh_token: str = ""
    expires_at: int | None = None

    @property
    def is_valid(self) -> bool:
        if not self.access_token:
            return False
        if self.expires_at is None:
            return True
        return time.time() + 30 < self.expires_at


def jwt_expiry(token: str) -> Optional[int]:
    """Read exp without verifying the token; the API remains the authority."""
    parts = token.split(".")
    if len(parts) != 3:
        return None
    try:
        padded = parts[1] + "=" * (-len(parts[1]) % 4)
        payload = json.loads(base64.urlsafe_b64decode(padded.encode("ascii")))
    except (ValueError, TypeError):
        return None
    exp = payload.get("exp") if isinstance(payload, dict) else None
    return int(exp) if isinstance(exp, (int, float)) else None


class TokenStore(Protocol):
    def load(self) -> Optional[Tokens]: ...

    def save(self, tokens: Tokens) -> None: ...

    def clear(self) -> None: ...


class MemoryTokenStore:
    """Thread-safe in-memory token store, the default for AuthClient."""

    def __init__(self) -> None:
        self._lock = threading.RLock()
        self._tokens: Optional[Tokens] = None

    def load(self) -> Optional[Tokens]:
        with self._lock:
            return self._tokens

    def save(self, tokens: Tokens) -> None:
        with self._lock:
            self._tokens = tokens

    def clear(self) -> None:
        with self._lock:
            self._tokens = None
