-- 0024_admin_password_only: administrators are identified by password only.
--
-- SQLite cannot remove a column constraint in place, so rebuild the table and
-- copy the stored password hash.

CREATE TABLE admins_new (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    password_hash TEXT    NOT NULL CHECK (password_hash <> '')
);

INSERT INTO admins_new (id, password_hash)
SELECT id, password_hash FROM admins;

DROP TABLE admins;

ALTER TABLE admins_new RENAME TO admins;
