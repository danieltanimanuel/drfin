-- Assets phase 3: goals (targets and linked accounts) and asset value history. Run after assets_phase2.sql.
-- Additive only: new tables and one nullable column; existing rows are unaffected.

-- Goals are shared by all owners; targets are per owner.
CREATE TABLE IF NOT EXISTS goals (
    id          SERIAL PRIMARY KEY,
    name        VARCHAR(100) NOT NULL,
    inserted_at TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS goals_name_uq ON goals (lower(name));

INSERT INTO goals (name) VALUES ('Dana Darurat'), ('Dana Dingin'), ('Dana Pensiun')
ON CONFLICT (lower(name)) DO NOTHING;

ALTER TABLE assets ADD COLUMN IF NOT EXISTS goal_id INT REFERENCES goals(id);

CREATE TABLE IF NOT EXISTS goal_targets (
    owner_id INT NOT NULL REFERENCES users(id),
    goal_id  INT NOT NULL REFERENCES goals(id),
    amount   NUMERIC(24,2) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (owner_id, goal_id)
);

-- Bank money that counts toward a goal. amount NULL = whatever the other goals leave in the account.
CREATE TABLE IF NOT EXISTS goal_accounts (
    account_id INT NOT NULL REFERENCES accounts(id),
    goal_id    INT NOT NULL REFERENCES goals(id),
    amount     NUMERIC(24,2) CHECK (amount > 0),
    PRIMARY KEY (account_id, goal_id)
);

-- Every change of assets.current_value, for the trend chart. value NULL = cleared.
CREATE TABLE IF NOT EXISTS asset_values (
    id        SERIAL PRIMARY KEY,
    asset_id  INT NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    value     NUMERIC(24,2) CHECK (value >= 0),
    valued_at TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS asset_values_asset_idx ON asset_values (asset_id, valued_at);

-- Start the history from the values already set.
INSERT INTO asset_values (asset_id, value, valued_at)
SELECT a.id, a.current_value, COALESCE(a.valued_at, NOW())
FROM assets a
WHERE a.current_value IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM asset_values v WHERE v.asset_id = a.id);
