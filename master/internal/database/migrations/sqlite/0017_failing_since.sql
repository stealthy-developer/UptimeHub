-- The same as PostgreSQL's 0017: see there for what it is for
ALTER TABLE incidents ADD COLUMN failing_since text;
