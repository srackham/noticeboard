-- 0014_seed_crud_hints: populate the hints table with every CRUD form field.
--
-- Each default hint is the field's name. Existing rows are left unchanged.

INSERT OR IGNORE INTO hints (form, field, hint) VALUES
    ('clocks', 'label',        'label'),
    ('clocks', 'timezone',     'timezone'),
    ('clocks', 'enabled',      'enabled'),
    ('clocks', 'sort',         'sort'),

    ('xrates', 'updated_at',    'updated_at'),
    ('xrates', 'rate',          'rate'),
    ('xrates', 'currency_code', 'currency_code'),

    ('ships', 'updated_at', 'updated_at'),
    ('ships', 'ship_name',  'ship_name'),
    ('ships', 'imo',        'imo'),
    ('ships', 'arrives_at', 'arrives_at'),
    ('ships', 'departs_at', 'departs_at'),
    ('ships', 'berth',      'berth'),
    ('ships', 'agent',      'agent'),
    ('ships', 'cargo',      'cargo'),
    ('ships', 'last_port',  'last_port'),
    ('ships', 'next_port',  'next_port'),

    ('scans', 'timestamp',  'timestamp'),
    ('scans', 'consumed',   'consumed'),
    ('scans', 'scanner_id', 'scanner_id'),
    ('scans', 'client_ip',  'client_ip'),
    ('scans', 'type',       'type'),
    ('scans', 'data',       'data'),

    ('scanners', 'scanner_id', 'scanner_id'),
    ('scanners', 'client_ip',  'client_ip'),

    ('hints', 'form',  'form'),
    ('hints', 'field', 'field'),
    ('hints', 'hint',  'hint');
