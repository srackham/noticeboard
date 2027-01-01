-- 0027_logins: login events, linked to a user.
--
-- timestamp is the login time as server-local wall time (yyyy-mm-dd hh:mm).
-- Deleting a user deletes their logins.

CREATE TABLE logins (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp TEXT    NOT NULL CHECK (timestamp <> ''),
    user_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE
);

INSERT INTO hints (form, field, hint) VALUES
    ('logins', 'timestamp', 'timestamp'),
    ('logins', 'user_id',   'user_id');
