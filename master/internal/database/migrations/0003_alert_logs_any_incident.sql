-- Test alerts and agent offline/online alerts are not stored incidents, so
-- recording them failed on the foreign key AutoMigrate created from
-- alert_logs.incident_id to incidents. Drop that constraint.
DO $$
DECLARE
    con record;
BEGIN
    FOR con IN
        SELECT c.conname
        FROM pg_constraint c
        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
        WHERE c.contype = 'f' AND c.conrelid = 'alert_logs'::regclass AND a.attname = 'incident_id'
    LOOP
        EXECUTE format('ALTER TABLE alert_logs DROP CONSTRAINT %I', con.conname);
    END LOOP;
END $$;
