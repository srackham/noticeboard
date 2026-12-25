-- 0023_scans_client_ip_data_not_null: store blank scans.client_ip and
-- scans.data as '' rather than NULL, matching HTML form values.
--
-- Existing NULL values become ''. SQLite cannot change column constraints
-- with ALTER TABLE, so rebuild the table and copy its rows.

CREATE TABLE scans_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp    TEXT    NOT NULL CHECK (timestamp <> ''),
    consumed     INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1)),
    scanner_ip   TEXT    NOT NULL
                         CHECK (scanner_ip NOT GLOB '*[^0-9.]*'),
    client_ip    TEXT    NOT NULL DEFAULT ''
                         CHECK (client_ip NOT GLOB '*[^0-9.]*'),
    type         TEXT    NOT NULL CHECK (type IN (
                             'user', 'visitor', 'vehicle',
                             'dropoff_location', 'pickup_count',
                             'pickup_location', 'pickup_hour',
                             'pickup_minutes', 'odometer_digit',
                             'journey_out', 'journey_in',
                             'journey_pickup', 'journey_end',
                             'invalid', 'fx_start'
                         )),
    data         TEXT    NOT NULL DEFAULT ''
);

INSERT INTO scans_new (id, timestamp, consumed, scanner_ip, client_ip, type, data)
SELECT id, timestamp, consumed, scanner_ip,
       COALESCE(client_ip, ''), type, COALESCE(data, '')
FROM scans;

DROP TABLE scans;

ALTER TABLE scans_new RENAME TO scans;
