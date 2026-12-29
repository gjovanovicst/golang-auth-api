from __future__ import annotations

import hashlib
import hmac

WEBHOOK_SIGNATURE_HEADER = "X-Webhook-Signature"
WEBHOOK_SIGNATURE_PREFIX = "sha256="

WebhookPayload = str | bytes


def _payload_bytes(payload: WebhookPayload) -> bytes:
    return payload.encode("utf-8") if isinstance(payload, str) else payload


def sign_webhook_payload(secret: str, payload: WebhookPayload) -> str:
    """Return the signature value in the same format the server sends."""
    digest = hmac.new(secret.encode("utf-8"), _payload_bytes(payload), hashlib.sha256).hexdigest()
    return WEBHOOK_SIGNATURE_PREFIX + digest


def verify_webhook_signature(secret: str, payload: WebhookPayload, signature: str) -> bool:
    """Verify X-Webhook-Signature against the raw body, in constant time."""
    if not secret or not signature.startswith(WEBHOOK_SIGNATURE_PREFIX):
        return False
    try:
        supplied = bytes.fromhex(signature[len(WEBHOOK_SIGNATURE_PREFIX) :])
    except ValueError:
        return False
    if len(supplied) != hashlib.sha256().digest_size:
        return False
    expected = hmac.new(secret.encode("utf-8"), _payload_bytes(payload), hashlib.sha256).digest()
    return hmac.compare_digest(supplied, expected)
