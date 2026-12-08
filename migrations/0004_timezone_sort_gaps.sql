-- 0004_timezone_sort_gaps: space out the clock sort values by ten.
--
-- 0001 numbers the nine seeded clocks 1 to 9, which leaves no room to insert a
-- clock between two existing ones. Multiplying every value keeps the display
-- order and the UNIQUE constraint, and leaves nine free slots between clocks.
UPDATE timezones SET sort = sort * 10;
