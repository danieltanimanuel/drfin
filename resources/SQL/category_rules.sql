CREATE TABLE category_rules (
    id          SERIAL PRIMARY KEY,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    match_field TEXT NOT NULL CHECK (match_field IN ('description','merchant_pan','dest_account')),
    match_type  TEXT NOT NULL CHECK (match_type IN ('contains','exact')),
    pattern     TEXT NOT NULL,
    priority    INTEGER NOT NULL DEFAULT 0,
    active      BOOLEAN NOT NULL DEFAULT TRUE
);