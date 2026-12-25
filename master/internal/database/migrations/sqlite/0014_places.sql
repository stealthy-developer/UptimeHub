-- The same as PostgreSQL's 0014: see there for what these are for
ALTER TABLE services ADD COLUMN also_from text NOT NULL DEFAULT '{}';

CREATE TABLE service_places (
    service_id    text NOT NULL,
    agent_id      text NOT NULL,
    is_up         boolean NOT NULL,
    status_code   integer NOT NULL DEFAULT 0,
    response_time integer NOT NULL DEFAULT 0,
    error_message text NOT NULL DEFAULT '',
    checked_at    text NOT NULL,
    seen_at       text NOT NULL,
    failures      integer NOT NULL DEFAULT 0,
    failing_since text,
    warned_at     text,
    PRIMARY KEY (service_id, agent_id)
) WITHOUT ROWID;

ALTER TABLE incidents ADD COLUMN taken_by text NOT NULL DEFAULT '';
ALTER TABLE incidents ADD COLUMN taken_at text;
