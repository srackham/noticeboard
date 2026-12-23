-- 0009_rename_scanner_name_to_scanner_id: name the column after the scanner ID.
ALTER TABLE scans RENAME COLUMN scanner_name TO scanner_id;
