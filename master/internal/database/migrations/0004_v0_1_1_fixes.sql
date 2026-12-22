-- Services are private and only become public when someone says so. The
-- master always writes the value itself; this keeps the column's default in
-- line. Existing rows are not changed: a service stored as public by mistake
-- looks the same as one made public on purpose.
ALTER TABLE services ALTER COLUMN is_public SET DEFAULT false;
UPDATE services SET is_public = false WHERE is_public IS NULL;
ALTER TABLE services ALTER COLUMN is_public SET NOT NULL;
UPDATE notification_channels SET enabled = true WHERE enabled IS NULL;
ALTER TABLE notification_channels ALTER COLUMN enabled SET NOT NULL;

-- Tells agents apart that have the same name in different clusters. Empty
-- for agents that registered before 0.1.1, until they register again.
ALTER TABLE agents ADD COLUMN IF NOT EXISTS cluster_id varchar(64) NOT NULL DEFAULT '';

-- A deleted agent group no longer keeps its name reserved.
DROP INDEX IF EXISTS idx_agent_groups_name;
CREATE UNIQUE INDEX idx_agent_groups_name ON agent_groups (name) WHERE deleted_at IS NULL;

-- Services left behind by agent groups that were deleted before 0.1.1 kept
-- their last status forever. Treat them as deleting the group does now:
-- discovered ones go with their agent, manual ones stay without an agent.
UPDATE incidents SET status = 'resolved', resolved_at = now(), updated_at = now()
WHERE is_manual = false AND resolved_at IS NULL AND service_id IN (
    SELECT s.id FROM services s JOIN agents a ON a.id = s.agent_id
    WHERE a.deleted_at IS NOT NULL AND s.source = 'discovered'
);
UPDATE services SET deleted_at = now()
WHERE deleted_at IS NULL AND source = 'discovered'
  AND agent_id IN (SELECT id FROM agents WHERE deleted_at IS NOT NULL);
UPDATE services SET agent_id = NULL, status = 'unknown', updated_at = now()
WHERE deleted_at IS NULL AND source = 'manual'
  AND agent_id IN (SELECT id FROM agents WHERE deleted_at IS NOT NULL);
