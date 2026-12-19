-- Assets phase 6: optional target date per goal. Run after assets_phase5.sql.
-- Additive only: one nullable column; existing rows are unaffected.
ALTER TABLE goals ADD COLUMN IF NOT EXISTS target_date DATE;
