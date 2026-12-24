-- The same as PostgreSQL's 0012: see there for what these are for
ALTER TABLE services ADD COLUMN dns_record text NOT NULL DEFAULT '';

CREATE TABLE domains (
    name       text PRIMARY KEY,
    expires_at text,
    problem    text NOT NULL DEFAULT '',
    looked_at  text,
    next_look  text NOT NULL,
    warned     integer NOT NULL DEFAULT 0
);

ALTER TABLE sites ADD COLUMN response_times boolean NOT NULL DEFAULT false;
