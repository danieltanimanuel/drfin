-- Assets phase 2: selling and maturity. Run after assets.sql.
-- Additive only: two nullable columns; existing rows are unaffected.
ALTER TABLE assets ADD COLUMN IF NOT EXISTS maturity_date DATE;

-- Sell entries only: money received. Profit (or loss) = proceeds + amount, since amount is -cost.
ALTER TABLE asset_entries ADD COLUMN IF NOT EXISTS proceeds NUMERIC(24,2);
