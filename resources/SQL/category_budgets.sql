CREATE TABLE IF NOT EXISTS category_budgets (
    category_id INT PRIMARY KEY REFERENCES categories(id) ON DELETE CASCADE,
    amount      NUMERIC(18,2) NOT NULL CHECK (amount > 0)
);