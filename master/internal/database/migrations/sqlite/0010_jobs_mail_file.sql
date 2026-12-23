-- The same as PostgreSQL's 0010: see there for what these are for
ALTER TABLE services ADD COLUMN job_every integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN job_grace integer NOT NULL DEFAULT 0;
ALTER TABLE services ADD COLUMN ping_key text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN last_ping_at text;
ALTER TABLE services ADD COLUMN last_ping_problem text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_services_ping_key ON services (ping_key) WHERE ping_key <> '' AND deleted_at IS NULL;

CREATE TABLE subscribers (
    id           text PRIMARY KEY NOT NULL,
    email        text NOT NULL,
    token        text NOT NULL,
    confirmed_at text,
    asked_at     text NOT NULL,
    mailed_at    text,
    failures     integer NOT NULL DEFAULT 0,
    created_at   text
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_subscribers_email ON subscribers (email);
CREATE UNIQUE INDEX idx_subscribers_token ON subscribers (token);

CREATE TABLE visitor_mails (
    id         text PRIMARY KEY NOT NULL,
    subject    text NOT NULL,
    body       text NOT NULL,
    created_at text NOT NULL,
    done_at    text
) WITHOUT ROWID;

ALTER TABLE incident_updates ADD COLUMN mailed_at text;
ALTER TABLE maintenance_windows ADD COLUMN mailed_at text;
UPDATE incident_updates SET mailed_at = created_at;
UPDATE maintenance_windows SET mailed_at = created_at;
CREATE INDEX idx_incident_updates_not_mailed ON incident_updates (created_at) WHERE mailed_at IS NULL;

ALTER TABLE notification_channels ADD COLUMN source text NOT NULL DEFAULT 'manual';
