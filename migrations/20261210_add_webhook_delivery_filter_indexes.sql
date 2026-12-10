-- Migration: 20261210_add_webhook_delivery_filter_indexes
-- Description: Indexes for the filtered, paginated delivery log added with the
--              redelivery/dead-letter work. The GUI and the Admin API filter by
--              endpoint (or app), status and creation time, always ordered newest
--              first, so the composite indexes lead with the scope column and end
--              with created_at.

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_endpoint_created
    ON webhook_deliveries (endpoint_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_app_created
    ON webhook_deliveries (app_id, created_at DESC);

-- "Retry all failed" and the failed/dead_letter filters scan terminal failures.
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_endpoint_outcome
    ON webhook_deliveries (endpoint_id, success, dead_letter);
