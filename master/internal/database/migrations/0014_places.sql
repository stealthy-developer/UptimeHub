-- Other agents that check the same address, next to agent_id. With any of
-- them, a service is down when more than half of these places can't reach it.
ALTER TABLE services ADD COLUMN IF NOT EXISTS also_from uuid[] NOT NULL DEFAULT '{}';

-- The newest check of such a service from each place. check_results only has
-- the checks that say how the service is. seen_at is when it arrived, by the
-- master's clock; failures counts those in a row, since failing_since; and
-- warned_at is empty while nobody was told that only this place can't reach it.
CREATE TABLE IF NOT EXISTS service_places (
    service_id    uuid NOT NULL,
    agent_id      uuid NOT NULL,
    is_up         boolean NOT NULL,
    status_code   integer NOT NULL DEFAULT 0,
    response_time integer NOT NULL DEFAULT 0,
    error_message text NOT NULL DEFAULT '',
    checked_at    timestamptz NOT NULL,
    seen_at       timestamptz NOT NULL,
    failures      integer NOT NULL DEFAULT 0,
    failing_since timestamptz,
    warned_at     timestamptz,
    PRIMARY KEY (service_id, agent_id)
);

-- Who looks after an incident, and since when; empty while nobody does
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS taken_by text NOT NULL DEFAULT '';
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS taken_at timestamptz;
