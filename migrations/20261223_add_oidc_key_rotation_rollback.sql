-- Rollback for 20261223_add_oidc_key_rotation.sql.
-- Dropping the columns forgets the rotation state: the current private key stays, the
-- previous public key stops being published (ID tokens signed before the rotation will
-- fail verification), and the kid reverts to the application UUID.

ALTER TABLE applications
    DROP COLUMN IF EXISTS oidc_current_key_id,
    DROP COLUMN IF EXISTS oidc_previous_public_key,
    DROP COLUMN IF EXISTS oidc_previous_key_id,
    DROP COLUMN IF EXISTS oidc_previous_key_retire_at;
