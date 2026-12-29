-- Migration: 20261240_add_webhook_claim_lease
-- Description: Additive retry-claim lease for multi-replica webhook workers. A replica
--              claims due retry rows atomically and records a bounded lease; another
--              replica skips them until the lease expires. Existing rows remain unclaimed
--              and are immediately eligible on the next worker tick.

ALTER TABLE webhook_deliveries
    ADD COLUMN IF NOT EXISTS claimed_by VARCHAR(128),
    ADD COLUMN IF NOT EXISTS claimed_until TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_claimed_until
    ON webhook_deliveries (claimed_until)
    WHERE claimed_until IS NOT NULL;
