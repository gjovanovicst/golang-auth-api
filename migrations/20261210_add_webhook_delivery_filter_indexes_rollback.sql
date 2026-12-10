-- Rollback: 20261210_add_webhook_delivery_filter_indexes
-- Description: Drop the indexes added for the filtered delivery log. Queries keep
--              working after this runs; they only fall back to the single-column
--              indexes GORM created for endpoint_id and app_id.

DROP INDEX IF EXISTS idx_webhook_deliveries_endpoint_created;
DROP INDEX IF EXISTS idx_webhook_deliveries_app_created;
DROP INDEX IF EXISTS idx_webhook_deliveries_endpoint_outcome;
