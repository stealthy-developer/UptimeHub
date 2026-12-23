-- What each alert said, so that the admin can show the last ones
ALTER TABLE alert_logs ADD COLUMN IF NOT EXISTS title text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_alert_logs_created_at ON alert_logs (created_at);
