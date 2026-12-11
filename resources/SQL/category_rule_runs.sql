-- History of "run category rules" on existing transactions. Items are copies, so
-- later edits to transactions, categories or rules do not rewrite past entries.
CREATE TABLE category_rule_runs (
    id            SERIAL PRIMARY KEY,
    run_at        TIMESTAMP NOT NULL DEFAULT NOW(),
    owner_id      INTEGER REFERENCES users(id), -- NULL means all owners
    updated_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE category_rule_run_items (
    id             SERIAL PRIMARY KEY,
    run_id         INTEGER NOT NULL REFERENCES category_rule_runs(id) ON DELETE CASCADE,
    transaction_id INTEGER NOT NULL,
    trade_date     DATE NOT NULL,
    description    VARCHAR(1000) NOT NULL,
    account_name   TEXT NOT NULL,
    amount         NUMERIC(24,2) NOT NULL,
    category_name  TEXT NOT NULL
);

CREATE INDEX category_rule_run_items_run_id_idx ON category_rule_run_items (run_id);
