-- 0017_scans_client_ip_nullable_fx: allow a scan's client_ip to be NULL and
-- allow 'fx' as a scans.type value.
--
-- SQLite cannot drop a NOT NULL or change a CHECK constraint with ALTER TABLE,
-- so rebuild the table and copy its rows.

CREATE TABLE scans_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp    TEXT    NOT NULL CHECK (timestamp <> ''),
    consumed     INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1)),
    scanner_id   TEXT    NOT NULL DEFAULT '',
    client_ip    TEXT    DEFAULT ''
                         CHECK (client_ip NOT GLOB '*[^0-9.]*'),
    type         TEXT    NOT NULL CHECK (type IN (
                             'user', 'visitor', 'vehicle',
                             'dropoff_location', 'pickup_count',
                             'pickup_location', 'pickup_hour',
                             'pickup_minutes', 'odometer_digit', 'sentinel',
                             'unknown', 'fx'
                         )),
    data         TEXT    NOT NULL CHECK (data <> '')
);

INSERT INTO scans_new (id, timestamp, consumed, scanner_id, client_ip, type, data)
SELECT id, timestamp, consumed, scanner_id, client_ip, type, data FROM scans;

DROP TABLE scans;

ALTER TABLE scans_new RENAME TO scans;
