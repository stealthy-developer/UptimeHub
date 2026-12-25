-- What an alert channel hears about: services in these groups, and these
-- services. Both empty is everything.
ALTER TABLE notification_channels ADD COLUMN IF NOT EXISTS only_groups jsonb NOT NULL DEFAULT '[]';
ALTER TABLE notification_channels ADD COLUMN IF NOT EXISTS only_services uuid[] NOT NULL DEFAULT '{}';

-- The language that a visitor gets emails in, such as de. Empty is English.
ALTER TABLE subscribers ADD COLUMN IF NOT EXISTS language text NOT NULL DEFAULT '';

-- The same email in other languages: {"de": "..."}
ALTER TABLE visitor_mails ADD COLUMN IF NOT EXISTS subjects jsonb NOT NULL DEFAULT '{}';
ALTER TABLE visitor_mails ADD COLUMN IF NOT EXISTS bodies jsonb NOT NULL DEFAULT '{}';
