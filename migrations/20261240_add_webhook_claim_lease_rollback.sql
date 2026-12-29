-- Rollback: 20261240_add_webhook_claim_lease
-- Description: Remove the webhook retry claim/lease columns. Running replicas fall back
--              to the previous unleased selection; export pending deliveries first if
--              claim ownership matters for an investigation.

DROP INDEX IF EXISTS idx_webhook_deliveries_claimed_until;

ALTER TABLE webhook_deliveries
    DROP COLUMN IF EXISTS claimed_until,
    DROP COLUMN IF EXISTS claimed_by;
