# 20261240 — Webhook retry claim lease

## Overview

Adds an additive claim/lease to `webhook_deliveries` so every API replica does not pick
the same due retry row. The claim guards only the short scheduling step that creates the
next attempt; the HTTP delivery itself remains at-least-once.

## Changes

- `webhook_deliveries.claimed_by` (`VARCHAR(128)`, nullable) — worker/instance identifier
  that currently owns the due row.
- `webhook_deliveries.claimed_until` (`TIMESTAMPTZ`, nullable) — lease expiry. Expired
  leases are reclaimable.
- Partial index `idx_webhook_deliveries_claimed_until` on `claimed_until`.

Existing rows have `claimed_by = NULL` and `claimed_until = NULL`, so they are eligible
immediately. The forward migration is additive and does not rewrite delivery history.

## Impact

- **Breaking:** No.
- **Compatibility:** Backward compatible; rolling deploy is safe. Older binaries ignore
  the new columns and continue their previous (unleased) behavior until all replicas are
  upgraded.
- **Rollback:** `20261240_add_webhook_claim_lease_rollback.sql` drops the index and both
  columns. A rollback removes lease ownership; pending retry rows remain intact.
