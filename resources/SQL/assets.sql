-- Assets: bonds, mutual funds, deposits, stock, gold... owned by an owner. Kept out of `accounts`.
-- Additive only: no existing table is altered. Needs PostgreSQL 13+ (trim_scale in queries).
CREATE TABLE IF NOT EXISTS assets (
    id            SERIAL PRIMARY KEY,
    owner_id      INT NOT NULL REFERENCES users(id),
    name          VARCHAR(255) NOT NULL,
    asset_type    VARCHAR(20) NOT NULL CHECK (asset_type IN ('Bond', 'Mutual Fund', 'Deposit', 'Stock', 'Gold', 'Other')),
    current_value NUMERIC(24,2) CHECK (current_value >= 0), -- typed by the user; NULL = not set
    valued_at     TIMESTAMP,
    inserted_at   TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS assets_owner_name_uq
    ON assets (owner_id, lower(name));

-- Opening: owned before drfin, no transaction. Buy: moved from a transaction. Sell: reserved for phase 2.
-- Cost of an asset = SUM(amount).
CREATE TABLE IF NOT EXISTS asset_entries (
    id             SERIAL PRIMARY KEY,
    asset_id       INT NOT NULL REFERENCES assets(id),
    transaction_id INT REFERENCES transactions(id),
    kind           VARCHAR(10) NOT NULL CHECK (kind IN ('Opening', 'Buy', 'Sell')),
    amount         NUMERIC(24,2) NOT NULL,
    quantity       NUMERIC(24,6), -- units, grams, lots; optional
    inserted_at    TIMESTAMP NOT NULL DEFAULT NOW(),
    CHECK ((kind = 'Sell' AND amount < 0) OR (kind <> 'Sell' AND amount > 0)),
    CHECK ((kind = 'Opening') = (transaction_id IS NULL))
);

CREATE INDEX IF NOT EXISTS asset_entries_asset_idx ON asset_entries (asset_id);
-- One asset per transaction, so undo always knows what to restore.
CREATE UNIQUE INDEX IF NOT EXISTS asset_entries_transaction_uq
    ON asset_entries (transaction_id) WHERE transaction_id IS NOT NULL;
