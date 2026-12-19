-- Only index attributed usage. The workload and settlement queries always scope by supplier and time.
CREATE INDEX CONCURRENTLY IF NOT EXISTS usage_logs_supplier_created_idx
    ON usage_logs (supplier_id, created_at)
    WHERE supplier_id IS NOT NULL;
