-- The same as PostgreSQL's 0011: see there for what these are for
ALTER TABLE services ADD COLUMN expect_text text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN status_codes text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN headers text NOT NULL DEFAULT '{}';
ALTER TABLE services ADD COLUMN slow_ms integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN slow_since text;
ALTER TABLE services ADD COLUMN slow_warned_at text;

ALTER TABLE maintenance_windows ADD COLUMN repeats text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN repeat_day integer NOT NULL DEFAULT 0;
ALTER TABLE maintenance_windows ADD COLUMN time_zone text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN repeat_of text;
