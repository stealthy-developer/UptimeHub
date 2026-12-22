-- The same as PostgreSQL's 0008: see there for what the columns are for
CREATE TABLE api_keys (
    id           text PRIMARY KEY NOT NULL,
    name         text NOT NULL,
    token        text NOT NULL,
    hint         text NOT NULL DEFAULT '',
    role         text NOT NULL,
    user_id      text NOT NULL REFERENCES admin_users (id) ON DELETE CASCADE,
    expires_at   text,
    last_used_at text,
    created_at   text
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_api_keys_token ON api_keys (token);
CREATE INDEX idx_api_keys_user_id ON api_keys (user_id);

ALTER TABLE admin_users ADD COLUMN sso_subject text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_admin_users_sso_subject ON admin_users (sso_subject) WHERE sso_subject <> '';

ALTER TABLE services ADD COLUMN annotated text NOT NULL DEFAULT '';

CREATE TABLE sites (
    id          integer PRIMARY KEY CHECK (id = 1),
    title       text NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    homepage    text NOT NULL DEFAULT '',
    color       text NOT NULL DEFAULT '',
    logo        blob,
    logo_type   text NOT NULL DEFAULT '',
    updated_at  text
);
