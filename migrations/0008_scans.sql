-- 0008_scans: scanned QR codes received by the /api/scan webhook.
--
-- timestamp is the scan time as server-local wall time (yyyy-mm-dd hh:mm).
-- consumed marks a scan that has been used. type is the kind of QR code
-- extracted from it, and data is the scanned QR code itself.

CREATE TABLE scans (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp    TEXT    NOT NULL CHECK (timestamp <> ''),
    consumed     INTEGER NOT NULL DEFAULT 0 CHECK (consumed IN (0, 1)),
    scanner_name TEXT    NOT NULL DEFAULT '',
    client_ip    TEXT    NOT NULL DEFAULT '',
    type         TEXT    NOT NULL CHECK (type IN (
                             'user', 'visitor', 'vehicle',
                             'dropoff_location', 'pickup_count',
                             'pickup_location', 'pickup_hour',
                             'pickup_minutes', 'odometer_digit', 'sentinel'
                         )),
    data         TEXT    NOT NULL CHECK (data <> '')
);
