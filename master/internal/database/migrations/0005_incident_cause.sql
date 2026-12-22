-- Why the service was seen as down when the incident opened, such as
-- "HTTP 503 Service Unavailable". Empty for manual incidents and for ones
-- opened before 0.2.0. Shown to admins and in alerts, not on the status page.
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS cause varchar(255) NOT NULL DEFAULT '';
