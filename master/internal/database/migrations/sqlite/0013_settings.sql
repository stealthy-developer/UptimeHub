-- PostgreSQL gets this table with its 0013. It is here since 0006, so this
-- only keeps the numbers the same.
CREATE TABLE IF NOT EXISTS settings (
    name  text PRIMARY KEY NOT NULL,
    value text NOT NULL
) WITHOUT ROWID;
