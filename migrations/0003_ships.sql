-- 0003_ships: the ship schedule cache and its configuration.
--
-- The ships table is a cache of the Port of Tauranga shipping CSV feed. The
-- updater clears it and inserts every usable row from the feed. The id column
-- exists so the generic administration table layer can address a row.
--
-- updated_at is the feed's generation time (its Date column) as server-local
-- wall time (yyyy-mm-dd hh:mm). arrives_at and departs_at are the feed's Arrives
-- and Departs times, also as server-local wall time (the feed gives local times
-- at the port, Pacific/Auckland).
-- A blank arrives_at or departs_at is stored as an empty string.

CREATE TABLE ships (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    updated_at TEXT    NOT NULL CHECK (updated_at <> ''),
    ship_name  TEXT    NOT NULL DEFAULT '',
    imo        TEXT    NOT NULL DEFAULT '',
    arrives_at TEXT    NOT NULL DEFAULT '',
    departs_at TEXT    NOT NULL DEFAULT '',
    berth      TEXT    NOT NULL DEFAULT '',
    agent      TEXT    NOT NULL DEFAULT '',
    cargo      TEXT    NOT NULL DEFAULT '',
    last_port  TEXT    NOT NULL DEFAULT '',
    next_port  TEXT    NOT NULL DEFAULT ''
);

ALTER TABLE settings ADD COLUMN ships_schedule
    TEXT NOT NULL DEFAULT '01:00';
