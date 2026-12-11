-- Receivables: money friends/family owe an owner. Kept out of `accounts` on purpose.
-- Additive only: no existing table is altered.
CREATE TABLE IF NOT EXISTS receivables (
    id          SERIAL PRIMARY KEY,
    owner_id    INT NOT NULL REFERENCES users(id),
    name        VARCHAR(255) NOT NULL,
    inserted_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS receivables_owner_name_uq
    ON receivables (owner_id, lower(name));

-- Loan:      positive, transaction_id = the split Expense.
-- Repayment: negative, transaction_id = the positive Adjustment on the receiving account.
-- Outstanding for a person = SUM(amount).
CREATE TABLE IF NOT EXISTS receivable_entries (
    id             SERIAL PRIMARY KEY,
    receivable_id  INT NOT NULL REFERENCES receivables(id),
    transaction_id INT NOT NULL REFERENCES transactions(id),
    kind           VARCHAR(10) NOT NULL CHECK (kind IN ('Loan', 'Repayment')),
    amount         NUMERIC(18,2) NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    inserted_at    TIMESTAMP NOT NULL DEFAULT NOW(),
    CHECK ((kind = 'Loan' AND amount > 0) OR (kind = 'Repayment' AND amount < 0))
);

CREATE INDEX IF NOT EXISTS receivable_entries_receivable_idx ON receivable_entries (receivable_id);
CREATE INDEX IF NOT EXISTS receivable_entries_transaction_idx ON receivable_entries (transaction_id);
