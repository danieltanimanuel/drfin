-- Assets phase 5: one target per goal, shared by all owners. Run after assets_phase4.sql.
-- Additive: goal_targets is kept but no longer read. Where owners set different targets,
-- the largest becomes the shared one. Safe to run again: the copy happens only once.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'goals' AND column_name = 'target') THEN
        ALTER TABLE goals ADD COLUMN target NUMERIC(24,2) CHECK (target > 0);
        UPDATE goals g SET target = (SELECT MAX(t.amount) FROM goal_targets t WHERE t.goal_id = g.id);
    END IF;
END $$;
