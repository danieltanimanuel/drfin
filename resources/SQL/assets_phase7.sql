-- Assets phase 7: exchange rates for the net worth view. Run after pocket_valas.sql.
-- Additive only: one new table; no existing table or row is touched.
-- Latest rate per currency and source, in rupiah per 1 unit. Refreshed by POST /fx-rates/sync.
CREATE TABLE IF NOT EXISTS fx_rates (
    currency   VARCHAR(3)    NOT NULL,
    source     VARCHAR(10)   NOT NULL CHECK (source IN ('BCA', 'Market')), -- BCA = e-Rate, Market = mid-market reference
    buy        NUMERIC(24,6) NOT NULL CHECK (buy > 0),                     -- BCA: what the bank pays you
    sell       NUMERIC(24,6) NOT NULL CHECK (sell > 0),                    -- Market: same as buy
    quoted_at  VARCHAR(50)   NOT NULL DEFAULT '',                          -- time as published by the source
    fetched_at TIMESTAMP     NOT NULL DEFAULT NOW(),
    PRIMARY KEY (currency, source)
);
