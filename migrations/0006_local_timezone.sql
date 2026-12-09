-- 0006_local_timezone: the IANA zone of stored date/time timestamps.
--
-- An empty value, the default, means the server's local zone. The zone (or
-- blank) is checked in Go, because SQLite cannot validate IANA names.
ALTER TABLE settings ADD COLUMN local_timezone TEXT NOT NULL DEFAULT '';
