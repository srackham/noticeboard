-- 0019_scans_scanner_ip: replace scans.scanner_id with scans.scanner_ip,
-- drop the default on scans.client_ip and the CHECK on scans.data.
--
-- SQLite cannot change columns or constraints with ALTER TABLE, so rebuild the
-- table and copy its rows. Old scanner_id values that are not IPv4-shaped are
-- stored as an empty scanner_ip.

CREATE TABLE scans_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp    TEXT    NOT NULL CHECK (timestamp <> ''),
    consumed     INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1)),
    scanner_ip   TEXT    NOT NULL
                         CHECK (scanner_ip NOT GLOB '*[^0-9.]*'),
    client_ip    TEXT    CHECK (client_ip NOT GLOB '*[^0-9.]*'),
    type         TEXT    NOT NULL CHECK (type IN (
                             'user', 'visitor', 'vehicle',
                             'dropoff_location', 'pickup_count',
                             'pickup_location', 'pickup_hour',
                             'pickup_minutes', 'odometer_digit', 'sentinel',
                             'invalid', 'fx'
                         )),
    data         TEXT    NOT NULL
);

INSERT INTO scans_new (id, timestamp, consumed, scanner_ip, client_ip, type, data)
SELECT id, timestamp, consumed,
       CASE WHEN scanner_id NOT GLOB '*[^0-9.]*' THEN scanner_id ELSE '' END,
       client_ip, type, data
FROM scans;

DROP TABLE scans;

ALTER TABLE scans_new RENAME TO scans;

UPDATE hints
SET field = 'scanner_ip',
    hint  = CASE WHEN hint = 'scanner_id' THEN 'scanner_ip' ELSE hint END
WHERE form = 'scans' AND field = 'scanner_id';
