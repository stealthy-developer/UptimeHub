-- Baseline schema: the tables the master created with GORM AutoMigrate
-- before versioned migrations existed. Every statement is idempotent so
-- existing databases adopt this baseline without changes. Needs PostgreSQL
-- 13+ for gen_random_uuid().

CREATE TABLE IF NOT EXISTS agent_groups (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       varchar(255) NOT NULL,
    token      varchar(512) NOT NULL,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_groups_name ON agent_groups (name);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_groups_token ON agent_groups (token);
CREATE INDEX IF NOT EXISTS idx_agent_groups_deleted_at ON agent_groups (deleted_at);

CREATE TABLE IF NOT EXISTS agents (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_group_id uuid,
    name           varchar(255) NOT NULL,
    token          varchar(512) NOT NULL,
    status         varchar(20) DEFAULT 'pending',
    last_heartbeat timestamptz,
    metadata       jsonb DEFAULT '{}',
    created_at     timestamptz,
    updated_at     timestamptz,
    deleted_at     timestamptz
);
CREATE INDEX IF NOT EXISTS idx_agents_agent_group_id ON agents (agent_group_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agents_token ON agents (token);
CREATE INDEX IF NOT EXISTS idx_agents_deleted_at ON agents (deleted_at);

CREATE TABLE IF NOT EXISTS services (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id          uuid,
    name              varchar(255) NOT NULL,
    type              varchar(50) NOT NULL DEFAULT 'http',
    url               varchar(2048) NOT NULL,
    check_interval    bigint DEFAULT 30,
    timeout           bigint DEFAULT 10,
    retries           bigint DEFAULT 3,
    failure_threshold bigint DEFAULT 3,
    status            varchar(20) DEFAULT 'unknown',
    is_public         boolean DEFAULT true,
    group_name        varchar(255),
    source            varchar(20) NOT NULL DEFAULT 'manual',
    discovery_key     varchar(512),
    created_at        timestamptz,
    updated_at        timestamptz,
    deleted_at        timestamptz
);
CREATE INDEX IF NOT EXISTS idx_services_agent_id ON services (agent_id);
CREATE INDEX IF NOT EXISTS idx_services_discovery_key ON services (discovery_key);
CREATE INDEX IF NOT EXISTS idx_services_deleted_at ON services (deleted_at);

CREATE TABLE IF NOT EXISTS check_results (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    service_id    uuid NOT NULL,
    agent_id      uuid NOT NULL,
    status_code   bigint,
    response_time bigint,
    is_up         boolean NOT NULL,
    error_message text,
    checked_at    timestamptz NOT NULL,
    created_at    timestamptz
);
CREATE INDEX IF NOT EXISTS idx_check_service_time ON check_results (service_id, checked_at);
CREATE INDEX IF NOT EXISTS idx_check_results_agent_id ON check_results (agent_id);

CREATE TABLE IF NOT EXISTS uptime_aggregations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    service_id      uuid NOT NULL,
    period_start    timestamptz NOT NULL,
    period_end      timestamptz NOT NULL,
    period_type     varchar(10) NOT NULL,
    total_checks    bigint DEFAULT 0,
    successful      bigint DEFAULT 0,
    uptime_pct      decimal(5,2),
    avg_response_ms bigint
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agg_unique ON uptime_aggregations (service_id, period_start, period_type);

CREATE TABLE IF NOT EXISTS incidents (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    service_id  uuid,
    title       varchar(500) NOT NULL,
    description text,
    status      varchar(20) DEFAULT 'investigating',
    severity    varchar(20) DEFAULT 'minor',
    started_at  timestamptz DEFAULT now(),
    resolved_at timestamptz,
    is_manual   boolean DEFAULT false,
    created_at  timestamptz,
    updated_at  timestamptz
);
CREATE INDEX IF NOT EXISTS idx_incidents_service_id ON incidents (service_id);

CREATE TABLE IF NOT EXISTS incident_updates (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id uuid NOT NULL,
    status      varchar(20) NOT NULL,
    message     text NOT NULL,
    created_at  timestamptz
);
CREATE INDEX IF NOT EXISTS idx_incident_updates_incident_id ON incident_updates (incident_id);

CREATE TABLE IF NOT EXISTS maintenance_windows (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title           varchar(500) NOT NULL,
    description     text,
    service_ids     uuid[],
    scheduled_start timestamptz NOT NULL,
    scheduled_end   timestamptz NOT NULL,
    created_at      timestamptz
);

CREATE TABLE IF NOT EXISTS admin_users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         varchar(255) NOT NULL,
    password_hash varchar(255) NOT NULL,
    name          varchar(255),
    role          varchar(20) DEFAULT 'admin',
    created_at    timestamptz,
    updated_at    timestamptz,
    deleted_at    timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_admin_users_email ON admin_users (email);
CREATE INDEX IF NOT EXISTS idx_admin_users_deleted_at ON admin_users (deleted_at);

CREATE TABLE IF NOT EXISTS notification_channels (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       varchar(255) NOT NULL,
    type       varchar(50) NOT NULL,
    config     jsonb DEFAULT '{}',
    enabled    boolean DEFAULT true,
    created_at timestamptz,
    updated_at timestamptz,
    deleted_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_notification_channels_deleted_at ON notification_channels (deleted_at);

CREATE TABLE IF NOT EXISTS alert_logs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id  uuid NOT NULL,
    incident_id uuid NOT NULL,
    status      varchar(50) NOT NULL,
    error       text,
    created_at  timestamptz
);
CREATE INDEX IF NOT EXISTS idx_alert_logs_channel_id ON alert_logs (channel_id);
CREATE INDEX IF NOT EXISTS idx_alert_logs_incident_id ON alert_logs (incident_id);

-- Foreign keys, added only where the column has none yet (databases created
-- by AutoMigrate already have GORM's own constraints).
DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN
        SELECT * FROM (VALUES
            ('agents',           'agent_group_id', 'agent_groups',          'fk_agent_groups_agents'),
            ('services',         'agent_id',       'agents',                'fk_agents_services'),
            ('incidents',        'service_id',     'services',              'fk_incidents_service'),
            ('incident_updates', 'incident_id',    'incidents',             'fk_incidents_updates'),
            ('alert_logs',       'channel_id',     'notification_channels', 'fk_alert_logs_channel')
        ) AS t(tbl, col, ref, name)
    LOOP
        IF NOT EXISTS (
            SELECT 1
            FROM pg_constraint c
            JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
            WHERE c.contype = 'f' AND c.conrelid = fk.tbl::regclass AND a.attname = fk.col
        ) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I FOREIGN KEY (%I) REFERENCES %I (id)',
                           fk.tbl, fk.name, fk.col, fk.ref);
        END IF;
    END LOOP;
END $$;
