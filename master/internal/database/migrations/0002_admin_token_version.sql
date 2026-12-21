-- Sessions carry the user's token version; bumping it signs the user out
-- everywhere (password change, role change).
ALTER TABLE admin_users ADD COLUMN IF NOT EXISTS token_version bigint NOT NULL DEFAULT 0;
