-- 0026_users: people who use the noticeboard, each identified by a 4 digit PIN.
--
-- pin is stored as text so that a leading zero is kept. The phone and email
-- columns are optional.

CREATE TABLE users (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    first_name TEXT    NOT NULL CHECK (first_name <> '' AND first_name = trim(first_name)),
    last_name  TEXT    NOT NULL CHECK (last_name <> '' AND last_name = trim(last_name)),
    pin        TEXT    NOT NULL CHECK (pin GLOB '[0-9][0-9][0-9][0-9]'),
    phone      TEXT    NOT NULL DEFAULT '',
    email      TEXT    NOT NULL DEFAULT ''
);

INSERT INTO hints (form, field, hint) VALUES
    ('users', 'first_name', 'first_name'),
    ('users', 'last_name',  'last_name'),
    ('users', 'pin',        'pin'),
    ('users', 'phone',      'phone'),
    ('users', 'email',      'email');
