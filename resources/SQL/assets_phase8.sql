-- Assets phase 8: bond coupon schedule. Run after assets_phase7.sql.
-- Additive only: two nullable columns; existing rows are unaffected.
ALTER TABLE assets ADD COLUMN IF NOT EXISTS coupon_months SMALLINT CHECK (coupon_months IN (1, 3, 6, 12)); -- months between coupons
ALTER TABLE assets ADD COLUMN IF NOT EXISTS coupon_from DATE; -- coupons before this date are not tracked
