-- Rollback: 20261209_add_webhook_secret_encryption
-- Description: Remove the encrypted webhook secret columns.
--
-- WARNING: dropping secret_enc destroys the only copy of every webhook signing
-- secret. After a rollback the plaintext `secret` column is empty, so receivers
-- cannot verify signatures until each endpoint's secret is rotated (the old
-- release writes plaintext again on rotation). Take a backup before running this
-- on a database that already served traffic with encryption enabled.

ALTER TABLE webhook_endpoints
    DROP COLUMN IF EXISTS secret_enc,
    DROP COLUMN IF EXISTS secret_key_version;
