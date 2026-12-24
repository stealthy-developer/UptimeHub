-- What the answer of a website has to look like: a text on the page, the
-- status codes that count as up ('' for 200 to 399), and headers to send,
-- whose values may be secrets.
ALTER TABLE services ADD COLUMN IF NOT EXISTS expect_text text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN IF NOT EXISTS status_codes text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN IF NOT EXISTS headers jsonb NOT NULL DEFAULT '{}';

-- Slower than slow_ms is slow; 0 never is. slow_since is empty while a service
-- is as fast as it should be, and slow_warned_at while nobody was told.
ALTER TABLE services ADD COLUMN IF NOT EXISTS slow_ms integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN IF NOT EXISTS slow_since timestamptz;
ALTER TABLE services ADD COLUMN IF NOT EXISTS slow_warned_at timestamptz;

-- Maintenance that comes back: '', daily, weekly or monthly, by the clock of
-- time_zone. Its row is always the present or the next time; the ones that are
-- over become rows of their own, with repeat_of, so that uptime leaves them out.
ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS repeats text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS repeat_day integer NOT NULL DEFAULT 0;
ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS time_zone text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS repeat_of uuid;
