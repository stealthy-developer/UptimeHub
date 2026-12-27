-- When the checks of a service began to fail. started_at is later: it is when
-- enough of them had failed to open the incident.
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS failing_since timestamptz;
