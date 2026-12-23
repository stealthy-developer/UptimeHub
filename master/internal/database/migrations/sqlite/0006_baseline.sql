-- The whole schema for a SQLite file. PostgreSQL gets the same tables from
-- 0001 to 0006; from 0007 on, a schema change is one file here and one there.
--
-- SQLite has fewer types: IDs, times and lists are text. Times are always UTC
-- and equally long (2026-12-22 08:30:00.000000+00:00), so that comparing the
-- text compares the times. The master's SQLite driver takes care of that.

CREATE TABLE agent_groups (
    id         text PRIMARY KEY NOT NULL,
    name       text NOT NULL,
    token      text NOT NULL,
    created_at text,
    updated_at text,
    deleted_at text
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_agent_groups_name ON agent_groups (name) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX idx_agent_groups_token ON agent_groups (token);

CREATE TABLE agents (
    id             text PRIMARY KEY NOT NULL,
    agent_group_id text REFERENCES agent_groups (id),
    name           text NOT NULL,
    cluster_id     text NOT NULL DEFAULT '',
    token          text NOT NULL,
    status         text DEFAULT 'pending',
    last_heartbeat text,
    metadata       text DEFAULT '{}',
    built_in       boolean NOT NULL DEFAULT false,
    created_at     text,
    updated_at     text,
    deleted_at     text
) WITHOUT ROWID;
CREATE INDEX idx_agents_agent_group_id ON agents (agent_group_id);
CREATE UNIQUE INDEX idx_agents_token ON agents (token);
CREATE UNIQUE INDEX idx_agents_built_in ON agents (built_in) WHERE built_in AND deleted_at IS NULL;

CREATE TABLE services (
    id                text PRIMARY KEY NOT NULL,
    agent_id          text REFERENCES agents (id),
    name              text NOT NULL,
    type              text NOT NULL DEFAULT 'http',
    url               text NOT NULL,
    check_interval    integer DEFAULT 30,
    timeout           integer DEFAULT 10,
    retries           integer DEFAULT 3,
    failure_threshold integer DEFAULT 3,
    status            text DEFAULT 'unknown',
    is_public         boolean NOT NULL DEFAULT false,
    group_name        text,
    source            text NOT NULL DEFAULT 'manual',
    discovery_key     text,
    created_at        text,
    updated_at        text,
    deleted_at        text
) WITHOUT ROWID;
CREATE INDEX idx_services_agent_id ON services (agent_id);
CREATE INDEX idx_services_discovery_key ON services (discovery_key);

-- By far the biggest table, so it is stored in the order it is read in
-- (by service and time) instead of next to an index in that order, which
-- halves its size.
CREATE TABLE check_results (
    id            text NOT NULL,
    service_id    text NOT NULL,
    agent_id      text NOT NULL,
    status_code   integer,
    response_time integer,
    is_up         boolean NOT NULL,
    error_message text,
    checked_at    text NOT NULL,
    created_at    text,
    PRIMARY KEY (service_id, checked_at, id)
) WITHOUT ROWID;

CREATE TABLE check_summaries (
    service_id   text NOT NULL,
    period_start text NOT NULL,
    total_ms     integer NOT NULL, -- response times of the successful checks together
    checks       integer NOT NULL,
    failures     integer NOT NULL,
    max_ms       integer,          -- slowest successful check, empty when none succeeded
    PRIMARY KEY (service_id, period_start)
) WITHOUT ROWID;

CREATE TABLE uptime_aggregations (
    id              text PRIMARY KEY NOT NULL,
    service_id      text NOT NULL,
    period_start    text NOT NULL,
    period_end      text NOT NULL,
    period_type     text NOT NULL,
    total_checks    integer DEFAULT 0,
    successful      integer DEFAULT 0,
    uptime_pct      real,
    avg_response_ms integer
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_agg_unique ON uptime_aggregations (service_id, period_start, period_type);

CREATE TABLE incidents (
    id          text PRIMARY KEY NOT NULL,
    service_id  text REFERENCES services (id),
    title       text NOT NULL,
    description text,
    status      text DEFAULT 'investigating',
    severity    text DEFAULT 'minor',
    cause       text NOT NULL DEFAULT '',
    started_at  text,
    resolved_at text,
    is_manual   boolean DEFAULT false,
    created_at  text,
    updated_at  text
) WITHOUT ROWID;
CREATE INDEX idx_incidents_service_id ON incidents (service_id);

CREATE TABLE incident_updates (
    id          text PRIMARY KEY NOT NULL,
    incident_id text NOT NULL REFERENCES incidents (id),
    status      text NOT NULL,
    message     text NOT NULL,
    created_at  text
) WITHOUT ROWID;
CREATE INDEX idx_incident_updates_incident_id ON incident_updates (incident_id);

CREATE TABLE maintenance_windows (
    id              text PRIMARY KEY NOT NULL,
    title           text NOT NULL,
    description     text,
    service_ids     text, -- {"id","id"}, empty for every service
    scheduled_start text NOT NULL,
    scheduled_end   text NOT NULL,
    created_at      text
) WITHOUT ROWID;

CREATE TABLE admin_users (
    id            text PRIMARY KEY NOT NULL,
    email         text NOT NULL,
    password_hash text NOT NULL,
    name          text,
    role          text DEFAULT 'admin',
    token_version integer NOT NULL DEFAULT 0,
    created_at    text,
    updated_at    text,
    deleted_at    text
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_admin_users_email ON admin_users (email);

CREATE TABLE notification_channels (
    id         text PRIMARY KEY NOT NULL,
    name       text NOT NULL,
    type       text NOT NULL,
    config     text DEFAULT '{}',
    enabled    boolean NOT NULL DEFAULT true,
    created_at text,
    updated_at text,
    deleted_at text
) WITHOUT ROWID;

CREATE TABLE alert_logs (
    id          text PRIMARY KEY NOT NULL,
    channel_id  text NOT NULL REFERENCES notification_channels (id),
    incident_id text NOT NULL,
    status      text NOT NULL,
    error       text,
    created_at  text
) WITHOUT ROWID;
CREATE INDEX idx_alert_logs_channel_id ON alert_logs (channel_id);
CREATE INDEX idx_alert_logs_incident_id ON alert_logs (incident_id);

-- What the master keeps for itself, such as the key that signs sessions when
-- JWT_SECRET is not set. Only here: with PostgreSQL that key is a setting.
CREATE TABLE settings (
    name  text PRIMARY KEY NOT NULL,
    value text NOT NULL
) WITHOUT ROWID;
