-- Bucket list: things to buy or do, by category and by why they are not bought yet.
-- Additive only: one new table, no change to existing ones. Run after assets_phase3.sql (goals).
CREATE TABLE IF NOT EXISTS bucket_items (
    id          SERIAL PRIMARY KEY,
    owner_id    INT REFERENCES users(id),          -- NULL = whole family
    name        VARCHAR(255) NOT NULL,
    category    VARCHAR(20) NOT NULL CHECK (category IN ('Holiday', 'Priority', 'Nice to have')),
    stage       VARCHAR(10) NOT NULL CHECK (stage IN ('Saving', 'Waiting', 'Bought', 'Dropped')),
    price       NUMERIC(24,2) CHECK (price > 0),   -- rupiah, optional
    target_date DATE,                              -- buy by / look again on
    note        TEXT,                              -- e.g. why not now
    goal_id     INT UNIQUE REFERENCES goals(id) ON DELETE SET NULL,
    closed_at   TIMESTAMP,
    inserted_at TIMESTAMP NOT NULL DEFAULT NOW()
);
