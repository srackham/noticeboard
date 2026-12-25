-- 0020_scans_data_nullable_type_fx_start: allow a scan's data to be NULL,
-- drop 'sentinel' from scans.type and rename 'fx' to 'fx_start'.
--
-- SQLite cannot change columns or constraints with ALTER TABLE, so rebuild the
-- table and copy its rows. Old 'fx' rows become 'fx_start'; old 'sentinel' rows
-- become 'invalid' so the copy satisfies the new CHECK.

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
                             'pickup_minutes', 'odometer_digit',
                             'invalid', 'fx_start'
                         )),
    data         TEXT
);

INSERT INTO scans_new (id, timestamp, consumed, scanner_ip, client_ip, type, data)
SELECT id, timestamp, consumed, scanner_ip, client_ip,
       CASE type
           WHEN 'fx' THEN 'fx_start'
           WHEN 'sentinel' THEN 'invalid'
           ELSE type
       END,
       data
FROM scans;

DROP TABLE scans;

ALTER TABLE scans_new RENAME TO scans;
