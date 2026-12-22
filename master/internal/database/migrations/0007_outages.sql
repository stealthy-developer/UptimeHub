-- Services that fail together are one outage, and people get one alert about
-- it. alerted_at and recovery_alerted_at stay empty until the alert went out,
-- so none is lost when the master restarts in between.
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS outage_id uuid;
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS alerted_at timestamptz;
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS recovery_alerted_at timestamptz;
UPDATE incidents SET outage_id = id, alerted_at = started_at, recovery_alerted_at = resolved_at
WHERE is_manual = false AND outage_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_incidents_outage_id ON incidents (outage_id);

-- What runs behind a service, and until when its certificate is valid
ALTER TABLE services ADD COLUMN IF NOT EXISTS version text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN IF NOT EXISTS release_state text NOT NULL DEFAULT '';
ALTER TABLE services ADD COLUMN IF NOT EXISTS cert_expires_at timestamptz;
ALTER TABLE services ADD COLUMN IF NOT EXISTS cert_warned integer NOT NULL DEFAULT 0;

-- What happened to a service: new versions, restarts, certificates
CREATE TABLE IF NOT EXISTS changes (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    service_id  uuid NOT NULL,
    kind        varchar(20) NOT NULL,
    summary     text NOT NULL,
    times       integer NOT NULL DEFAULT 1,
    happened_at timestamptz NOT NULL,
    created_at  timestamptz
);
CREATE INDEX IF NOT EXISTS idx_changes_service_id ON changes (service_id, happened_at);
