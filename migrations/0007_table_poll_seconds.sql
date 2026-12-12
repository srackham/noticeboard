-- 0007_table_poll_seconds: how often the administration table pages poll for
-- changes, in seconds. The grid compares a content version each time, so an
-- unchanged table is not redrawn.
ALTER TABLE settings ADD COLUMN table_poll_seconds INTEGER NOT NULL DEFAULT 5
    CHECK (table_poll_seconds BETWEEN 1 AND 59);
