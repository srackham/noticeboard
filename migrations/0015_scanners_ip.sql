-- 0015_scanners_ip: replace scanner_id with scanner_ip and make both IPs unique.
--
-- SQLite cannot drop or add constraints with ALTER TABLE, so rebuild the table.
-- The old scanner_id values are not IP addresses, so the new table starts empty.

CREATE TABLE scanners_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    scanner_ip TEXT    NOT NULL UNIQUE
                       CHECK (scanner_ip NOT GLOB '*[^0-9.]*'),
    client_ip  TEXT    NOT NULL UNIQUE
                       CHECK (client_ip NOT GLOB '*[^0-9.]*')
);

DROP TABLE scanners;

ALTER TABLE scanners_new RENAME TO scanners;

UPDATE hints
SET field = 'scanner_ip',
    hint  = CASE WHEN hint = 'scanner_id' THEN 'scanner_ip' ELSE hint END
WHERE form = 'scanners' AND field = 'scanner_id';
