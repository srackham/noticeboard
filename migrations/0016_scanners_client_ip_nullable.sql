-- 0016_scanners_client_ip_nullable: allow a scanner's client_ip to be NULL.
--
-- SQLite cannot drop a NOT NULL constraint with ALTER TABLE, so rebuild the
-- table and copy its rows.

CREATE TABLE scanners_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    scanner_ip TEXT    NOT NULL UNIQUE
                       CHECK (scanner_ip NOT GLOB '*[^0-9.]*'),
    client_ip  TEXT    UNIQUE
                       CHECK (client_ip NOT GLOB '*[^0-9.]*')
);

INSERT INTO scanners_new (id, scanner_ip, client_ip)
SELECT id, scanner_ip, client_ip FROM scanners;

DROP TABLE scanners;

ALTER TABLE scanners_new RENAME TO scanners;
