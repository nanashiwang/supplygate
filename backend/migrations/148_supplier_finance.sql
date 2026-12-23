-- Supplier finance module: withdrawal password, withdrawal requests, balance transfers, and statement official cost.

ALTER TABLE supplier_profiles
    ADD COLUMN IF NOT EXISTS payout_password_hash TEXT NOT NULL DEFAULT '';

ALTER TABLE supplier_settlement_statements
    ADD COLUMN IF NOT EXISTS official_amount DECIMAL(20, 10) NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS supplier_withdrawals (
    id BIGSERIAL PRIMARY KEY,
    supplier_id BIGINT NOT NULL REFERENCES supplier_profiles(id) ON DELETE CASCADE,
    amount DECIMAL(20, 10) NOT NULL,
    payee_method VARCHAR(32) NOT NULL,
    payee_account VARCHAR(256) NOT NULL,
    payee_nickname VARCHAR(80) NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    transfer_proof VARCHAR(256) NOT NULL DEFAULT '',
    reject_reason TEXT NOT NULL DEFAULT '',
    admin_note TEXT NOT NULL DEFAULT '',
    reviewed_by BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ NULL,
    paid_at TIMESTAMPTZ NULL,
    cancelled_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_supplier_withdrawals_supplier_created
    ON supplier_withdrawals(supplier_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_supplier_withdrawals_status_created
    ON supplier_withdrawals(status, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_supplier_withdrawals_one_pending
    ON supplier_withdrawals(supplier_id)
    WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS supplier_balance_transfers (
    id BIGSERIAL PRIMARY KEY,
    supplier_id BIGINT NOT NULL REFERENCES supplier_profiles(id) ON DELETE CASCADE,
    counterparty_supplier_id BIGINT NULL REFERENCES supplier_profiles(id) ON DELETE SET NULL,
    transfer_group_id VARCHAR(64) NOT NULL DEFAULT '',
    amount DECIMAL(20, 10) NOT NULL,
    kind VARCHAR(20) NOT NULL DEFAULT 'transfer',
    note TEXT NOT NULL DEFAULT '',
    created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_supplier_balance_transfers_supplier_created
    ON supplier_balance_transfers(supplier_id, created_at DESC);
