-- 0013_hints: editable form field hints, keyed by form and field.
--
-- CRUD table forms use the table slug as form and the field name as field.
-- Settings uses 'settings' as form. A missing row falls back to the field name.

CREATE TABLE hints (
    id    INTEGER PRIMARY KEY AUTOINCREMENT,
    form  TEXT NOT NULL CHECK (form <> '' AND form = trim(form)),
    field TEXT NOT NULL CHECK (field <> '' AND field = trim(field)),
    hint  TEXT NOT NULL CHECK (hint <> '' AND hint = trim(hint)),
    UNIQUE (form, field)
);

INSERT INTO hints (form, field, hint) VALUES
    ('settings', 'login_timeout',     'Login idle time-out in minutes'),
    ('settings', 'local_timezone',    'The time zone of stored date/time timestamps'),
    ('settings', 'title',             'Leave blank to hide the header'),
    ('settings', 'refresh_seconds',   'Clocks update interval in seconds'),
    ('settings', 'base_currency',     'ISO 4217 code shown in the third column header'),
    ('settings', 'currency_codes',    'Comma-separated ISO 4217 codes, in display order'),
    ('settings', 'xrates_schedule',   'Comma-separated times in HH:MM format; empty disables automatic updates'),
    ('settings', 'ships_schedule',    'Comma-separated times in HH:MM format; empty disables automatic updates'),
    ('settings', 'table_page_size',   'How many records each table page shows'),
    ('settings', 'table_poll_seconds','Polling interval in seconds (1..59)');
