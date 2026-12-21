-- Legacy usage retains the amount recorded at request time. New rows include
-- the matched tariff, or a pending marker if the settings store was unavailable.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS supplier_pricing JSONB;
