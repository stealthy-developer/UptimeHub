-- The same as PostgreSQL's 0015: see there for what these are for
ALTER TABLE incidents ADD COLUMN reminded_at text;
ALTER TABLE incidents ADD COLUMN reminders integer NOT NULL DEFAULT 0;

ALTER TABLE sites ADD COLUMN language text NOT NULL DEFAULT '';
