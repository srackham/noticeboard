-- 0029_visits: visit events, linked to a visitor.
--
-- timestamp is the visit time as stored wall time (yyyy-mm-dd hh:mm).
-- Deleting a visitor deletes their visits.

CREATE TABLE visits (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    timestamp  TEXT    NOT NULL CHECK (timestamp <> ''),
    visitor_id INTEGER NOT NULL REFERENCES visitors (id) ON DELETE CASCADE
);

INSERT INTO hints (form, field, hint) VALUES
    ('visits', 'timestamp',  'timestamp'),
    ('visits', 'visitor_id', 'visitor_id');
