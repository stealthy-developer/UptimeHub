-- Keys for scripts and pipelines. A key never does more than the person who
-- made it, and goes away with them. Only its hash is kept.
CREATE TABLE IF NOT EXISTS api_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         varchar(255) NOT NULL,
    token        varchar(512) NOT NULL,
    hint         varchar(20) NOT NULL DEFAULT '',
    role         varchar(20) NOT NULL,
    user_id      uuid NOT NULL REFERENCES admin_users (id) ON DELETE CASCADE,
    expires_at   timestamptz,
    last_used_at timestamptz,
    created_at   timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_keys_token ON api_keys (token);
CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys (user_id);

-- Who somebody is at the single sign-on provider; empty for the others
ALTER TABLE admin_users ADD COLUMN IF NOT EXISTS sso_subject text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_admin_users_sso_subject ON admin_users (sso_subject) WHERE sso_subject <> '';

-- What the annotations of a discovered service asked for the last time, to
-- notice when they change
ALTER TABLE services ADD COLUMN IF NOT EXISTS annotated text NOT NULL DEFAULT '';

-- How the status page looks. There is one row at most.
CREATE TABLE IF NOT EXISTS sites (
    id          integer PRIMARY KEY CHECK (id = 1),
    title       varchar(255) NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    homepage    text NOT NULL DEFAULT '',
    color       varchar(20) NOT NULL DEFAULT '',
    logo        bytea,
    logo_type   varchar(50) NOT NULL DEFAULT '',
    updated_at  timestamptz
);
