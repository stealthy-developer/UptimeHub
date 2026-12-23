-- Scheduled jobs, such as backups: services of type "heartbeat", which are up
-- as long as the job reports in time. ping_key is the secret part of the
-- address it calls.
ALTER TABLE services ADD COLUMN IF NOT EXISTS job_every integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN IF NOT EXISTS job_grace integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN IF NOT EXISTS ping_key varchar(100) NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN IF NOT EXISTS last_ping_at timestamptz;
ALTER TABLE services ADD COLUMN IF NOT EXISTS last_ping_problem text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_services_ping_key ON services (ping_key) WHERE ping_key <> '' AND deleted_at IS NULL;

-- Visitors who get incident news by email. They are deleted when they
-- unsubscribe. token is in the links of their emails.
CREATE TABLE IF NOT EXISTS subscribers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email        varchar(255) NOT NULL,
    token        varchar(64) NOT NULL,
    confirmed_at timestamptz,
    asked_at     timestamptz NOT NULL,
    mailed_at    timestamptz,
    failures     integer NOT NULL DEFAULT 0,
    created_at   timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_subscribers_email ON subscribers (email);
CREATE UNIQUE INDEX IF NOT EXISTS idx_subscribers_token ON subscribers (token);

-- News on its way to all of them. subscribers.mailed_at is how far each one is.
CREATE TABLE IF NOT EXISTS visitor_mails (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subject    text NOT NULL,
    body       text NOT NULL,
    created_at timestamptz NOT NULL,
    done_at    timestamptz
);

-- Empty until the news is in one of those emails
ALTER TABLE incident_updates ADD COLUMN IF NOT EXISTS mailed_at timestamptz;
ALTER TABLE maintenance_windows ADD COLUMN IF NOT EXISTS mailed_at timestamptz;
UPDATE incident_updates SET mailed_at = created_at WHERE mailed_at IS NULL;
UPDATE maintenance_windows SET mailed_at = created_at WHERE mailed_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_incident_updates_not_mailed ON incident_updates (created_at) WHERE mailed_at IS NULL;

-- Whether an alert channel comes from CONFIG_FILE ("file"), like services.source
ALTER TABLE notification_channels ADD COLUMN IF NOT EXISTS source varchar(20) NOT NULL DEFAULT 'manual';
