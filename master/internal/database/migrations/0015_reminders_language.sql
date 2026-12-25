-- When people were last reminded of an outage that nobody looks after, and how
-- often; empty and 0 while they weren't
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS reminded_at timestamptz;
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS reminders integer NOT NULL DEFAULT 0;

-- The language of the status page, such as de. Empty shows visitors the one of
-- their browser.
ALTER TABLE sites ADD COLUMN IF NOT EXISTS language text NOT NULL DEFAULT '';
