-- Assets phase 4: bond coupons. Run after assets_phase3.sql.
-- Additive only: two nullable columns and one new table; existing rows are unaffected.
ALTER TABLE assets ADD COLUMN IF NOT EXISTS coupon_rate NUMERIC(7,4) CHECK (coupon_rate >= 0 AND coupon_rate <= 100); -- % per year
ALTER TABLE assets ADD COLUMN IF NOT EXISTS face_value NUMERIC(24,2) CHECK (face_value > 0); -- NULL = bought at par (use cost)

-- Income transactions that are coupons of a bond. The transaction itself is not changed.
CREATE TABLE IF NOT EXISTS asset_coupons (
    transaction_id INT PRIMARY KEY REFERENCES transactions(id),
    asset_id       INT NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    inserted_at    TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS asset_coupons_asset_idx ON asset_coupons (asset_id);
