-- The master can check services itself. It does so as an agent of its own,
-- of which there is one.
ALTER TABLE agents ADD COLUMN IF NOT EXISTS built_in boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agents_built_in ON agents (built_in) WHERE built_in AND deleted_at IS NULL;

-- Check results older than RAW_CHECK_DAYS, added up in steps of 15 minutes.
-- The master moves them here while it runs; this migration moves nothing.
CREATE TABLE IF NOT EXISTS check_summaries (
    service_id   uuid NOT NULL,
    period_start timestamptz NOT NULL,
    total_ms     bigint NOT NULL,  -- response times of the successful checks together
    checks       integer NOT NULL,
    failures     integer NOT NULL,
    max_ms       integer,          -- slowest successful check, empty when none succeeded
    PRIMARY KEY (service_id, period_start)
);

-- Nothing looks checks up by agent, so this index only took up space
DROP INDEX IF EXISTS idx_check_results_agent_id;
