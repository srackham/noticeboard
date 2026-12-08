-- 0005_rename_timezones_to_clocks: the table holds clocks, so it and its
-- time zone column get matching names.
--
-- SQLite rewrites the table's UNIQUE and CHECK constraints for both renames.
ALTER TABLE timezones RENAME TO clocks;
ALTER TABLE clocks RENAME COLUMN zone TO timezone;
