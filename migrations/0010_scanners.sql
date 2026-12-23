-- 0010_scanners: scanner IDs and the client IPv4 address each one uses.

CREATE TABLE scanners (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    scanner_id TEXT    NOT NULL
                       CHECK (scanner_id <> '' AND scanner_id = trim(scanner_id)),
    client_ip  TEXT    NOT NULL CHECK (client_ip NOT GLOB '*[^0-9.]*')
);
