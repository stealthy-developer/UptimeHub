-- What the master keeps for itself, such as the key that signs sessions when
-- JWT_SECRET is not set. A SQLite file has had this table from the start.
CREATE TABLE IF NOT EXISTS settings (
    name  text PRIMARY KEY,
    value text NOT NULL
);
