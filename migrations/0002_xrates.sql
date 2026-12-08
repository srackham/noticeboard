-- 0002_xrates: exchange rates and their configuration.
--
-- The xrates table is a cache of Open Exchange Rates data. The updater clears
-- it and inserts one row per configured currency plus the base currency. The
-- id column exists so the generic administration table layer can address a
-- row; the rate logic uses currency_code.
--
-- updated_at is the fetch time as server-local wall time (yyyy-mm-dd hh:mm).
-- rate is the number of units of
-- currency_code per 1 USD.

CREATE TABLE xrates (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    updated_at    TEXT    NOT NULL CHECK (updated_at <> ''),
    rate          REAL    NOT NULL CHECK (rate > 0),
    currency_code TEXT    NOT NULL UNIQUE
                          CHECK (currency_code GLOB '[A-Z][A-Z][A-Z]')
);

ALTER TABLE settings ADD COLUMN base_currency
    TEXT NOT NULL DEFAULT 'NZD'
    CHECK (base_currency <> '');

ALTER TABLE settings ADD COLUMN currency_codes
    TEXT NOT NULL DEFAULT 'USD,AUD,CNY,EUR,JPY'
    CHECK (currency_codes <> '');

ALTER TABLE settings ADD COLUMN xrates_schedule
    TEXT NOT NULL DEFAULT '01:00';

ALTER TABLE settings ADD COLUMN rates_key
    TEXT NOT NULL DEFAULT '';
