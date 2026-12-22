-- Encrypted destination data is erased when a payment is recorded or voided.
ALTER TABLE supplier_settlement_statements
    ADD COLUMN IF NOT EXISTS payout_requested_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS payout_details TEXT,
    ADD COLUMN IF NOT EXISTS received_at TIMESTAMPTZ;
