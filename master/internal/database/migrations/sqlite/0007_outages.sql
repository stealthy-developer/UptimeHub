-- The same as PostgreSQL's 0007: see there for what the columns are for
ALTER TABLE incidents ADD COLUMN outage_id text;
ALTER TABLE incidents ADD COLUMN alerted_at text;
ALTER TABLE incidents ADD COLUMN recovery_alerted_at text;
UPDATE incidents SET outage_id = id, alerted_at = started_at, recovery_alerted_at = resolved_at
WHERE is_manual = false;
CREATE INDEX idx_incidents_outage_id ON incidents (outage_id);

ALTER TABLE services ADD COLUMN version text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN release_state text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN cert_expires_at text;
ALTER TABLE services ADD COLUMN cert_warned integer NOT NULL DEFAULT 0;

CREATE TABLE changes (
    id          text PRIMARY KEY NOT NULL,
    service_id  text NOT NULL,
    kind        text NOT NULL,
    summary     text NOT NULL,
    times       integer NOT NULL DEFAULT 1,
    happened_at text NOT NULL,
    created_at  text
) WITHOUT ROWID;
CREATE INDEX idx_changes_service_id ON changes (service_id, happened_at);
