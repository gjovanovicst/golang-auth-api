from __future__ import annotations

from typing import Any


class ApiError(Exception):
    """HTTP error returned by the Auth API."""

    def __init__(
        self,
        status_code: int,
        message: str,
        *,
        body: Any = None,
        request_id: str | None = None,
        raw: bytes | None = None,
    ) -> None:
        super().__init__(message or f"HTTP {status_code}")
        self.status_code = status_code
        self.message = message or ""
        self.body = body
        self.request_id = request_id
        self.raw = raw

    @classmethod
    def is_status(cls, error: BaseException, status_code: int) -> bool:
        return isinstance(error, ApiError) and error.status_code == status_code
