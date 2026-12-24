-- The type of DNS record that a service of the type dns looks up. What it must
-- say is in expect_text.
ALTER TABLE services ADD COLUMN IF NOT EXISTS dns_record text NOT NULL DEFAULT '';

-- Domain names of the services, and when they run out as their registry says
-- (empty when it doesn't). next_look is when it is asked again, and warned the
-- number of days of the last warning, 0 for none and -1 once it ran out.
CREATE TABLE IF NOT EXISTS domains (
    name       text PRIMARY KEY,
    expires_at timestamptz,
    problem    text NOT NULL DEFAULT '',
    looked_at  timestamptz,
    next_look  timestamptz NOT NULL,
    warned     integer NOT NULL DEFAULT 0
);

-- Show visitors how fast the services answer
ALTER TABLE sites ADD COLUMN IF NOT EXISTS response_times boolean NOT NULL DEFAULT false;
