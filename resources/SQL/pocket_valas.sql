-- Pocket Valas: account currency and the foreign amount of a transfer. Run after assets_phase6.sql.
-- Additive only: existing accounts become IDR; NULL dest_amount means the destination receives amount.
-- Deploy together with the matching code: older code cannot edit transactions once dest_amount exists.
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS currency VARCHAR(3) NOT NULL DEFAULT 'IDR';
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS dest_amount NUMERIC(24,2) CHECK (dest_amount > 0);
