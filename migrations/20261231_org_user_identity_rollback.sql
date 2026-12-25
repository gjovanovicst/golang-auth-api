-- Rollback for 20261231_org_user_identity.sql.
--
-- This migration merges duplicate identities, moves credentials/grants and deletes merged
-- user rows. It cannot be reversed safely in SQL. The supported rollback is:
--   1. restore the verified pre-migration backup,
--   2. deploy the previous binary,
--   3. run 20261230_org_user_identity_foundation_rollback.sql if you are also reverting
--      the org-identity foundation.
-- This script deliberately refuses to run so an operator cannot silently start from a
-- partially merged database.
DO $$
BEGIN
    RAISE EXCEPTION '20261231_org_user_identity cannot be rolled back in SQL; restore the pre-migration backup and deploy the previous binary';
END $$;
