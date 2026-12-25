-- 0022_scanners_names: add optional scanner_name and client_name fields
-- before their respective IP address fields.
--
-- SQLite cannot add columns in the middle of a table with ALTER TABLE, so
-- rebuild the table and copy its rows. Existing rows get blank names.

CREATE TABLE scanners_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    scanner_name TEXT    NOT NULL DEFAULT '',
    scanner_ip   TEXT    NOT NULL UNIQUE
                         CHECK (scanner_ip NOT GLOB '*[^0-9.]*'),
    client_name  TEXT    NOT NULL DEFAULT '',
    client_ip    TEXT    UNIQUE
                         CHECK (client_ip NOT GLOB '*[^0-9.]*')
);

INSERT INTO scanners_new (id, scanner_ip, client_ip)
SELECT id, scanner_ip, client_ip FROM scanners;

DROP TABLE scanners;

ALTER TABLE scanners_new RENAME TO scanners;
