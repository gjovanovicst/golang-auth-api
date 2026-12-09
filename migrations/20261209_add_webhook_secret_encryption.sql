-- Migration: 20261209_add_webhook_secret_encryption
-- Description: Store webhook signing secrets encrypted (AES-256-GCM) instead of plaintext.
--              secret_enc holds nonce||ciphertext, secret_key_version identifies the key
--              that produced it. The legacy `secret` column is kept for downgrade
--              compatibility and is emptied by the application backfill on startup.
--              Requires WEBHOOK_SECRET_ENCRYPTION_KEY (base64, 32 bytes) before the
--              service will start against a database that has encrypted rows.

ALTER TABLE webhook_endpoints
    ADD COLUMN IF NOT EXISTS secret_enc         BYTEA,
    ADD COLUMN IF NOT EXISTS secret_key_version SMALLINT NOT NULL DEFAULT 0;

COMMENT ON COLUMN webhook_endpoints.secret IS
    'Legacy plaintext signing secret. Emptied as soon as secret_enc is populated.';
COMMENT ON COLUMN webhook_endpoints.secret_enc IS
    'AES-256-GCM ciphertext (nonce || ciphertext) of the webhook signing secret.';
COMMENT ON COLUMN webhook_endpoints.secret_key_version IS
    'Version of WEBHOOK_SECRET_ENCRYPTION_KEY that produced secret_enc.';
