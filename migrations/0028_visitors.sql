-- 0028_visitors: people visiting the noticeboard, usually from a ship.
--
-- timestamp is the record creation time as server-local wall time
-- (yyyy-mm-dd hh:mm), inserted automatically. The remaining columns except
-- name may be blank.

CREATE TABLE visitors (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M', 'now', 'localtime'))
                        CHECK (timestamp <> ''),
    name        TEXT    NOT NULL CHECK (name <> '' AND name = trim(name)),
    nationality TEXT    NOT NULL DEFAULT '',
    rank        TEXT    NOT NULL DEFAULT '',
    ship_name   TEXT    NOT NULL DEFAULT '',
    ship_imo    TEXT    NOT NULL DEFAULT ''
);

INSERT INTO hints (form, field, hint) VALUES
    ('visitors', 'name',        'name'),
    ('visitors', 'nationality', 'nationality'),
    ('visitors', 'rank',        'rank'),
    ('visitors', 'ship_name',   'ship_name'),
    ('visitors', 'ship_imo',    'ship_imo');
