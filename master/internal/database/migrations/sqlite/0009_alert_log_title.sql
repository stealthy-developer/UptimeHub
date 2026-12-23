-- The same as PostgreSQL's 0009
ALTER TABLE alert_logs ADD COLUMN title text NOT NULL DEFAULT '';
CREATE INDEX idx_alert_logs_created_at ON alert_logs (created_at);
