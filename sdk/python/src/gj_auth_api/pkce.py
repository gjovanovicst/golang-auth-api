from __future__ import annotations

import base64
import hashlib
import secrets
from dataclasses import dataclass


@dataclass
class PKCEChallenge:
    verifier: str
    challenge: str


def generate_pkce() -> PKCEChallenge:
    verifier = secrets.token_urlsafe(32)
    digest = hashlib.sha256(verifier.encode("ascii")).digest()
    challenge = base64.urlsafe_b64encode(digest).rstrip(b"=").decode("ascii")
    return PKCEChallenge(verifier=verifier, challenge=challenge)


def random_state() -> str:
    return secrets.token_urlsafe(32)
