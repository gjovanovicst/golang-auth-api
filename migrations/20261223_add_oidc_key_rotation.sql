-- OIDC signing-key rotation state (#58).
-- Before the first rotation the key id is the application UUID (legacy behaviour) and
-- these columns are empty. After a rotation:
--   oidc_current_key_id          fingerprint of the new public key (kid in new ID tokens)
--   oidc_previous_public_key     PEM of the old public key, still published in JWKS
--   oidc_previous_key_id         kid the old key was published under (application UUID)
--   oidc_previous_key_retire_at  when to stop publishing the old key (>= one ID-token TTL)

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS oidc_current_key_id VARCHAR(100) DEFAULT '',
    ADD COLUMN IF NOT EXISTS oidc_previous_public_key TEXT DEFAULT '',
    ADD COLUMN IF NOT EXISTS oidc_previous_key_id VARCHAR(100) DEFAULT '',
    ADD COLUMN IF NOT EXISTS oidc_previous_key_retire_at TIMESTAMPTZ;
