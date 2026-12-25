-- The same as PostgreSQL's 0016: see there for what these are for
ALTER TABLE notification_channels ADD COLUMN only_groups text NOT NULL DEFAULT '[]';
ALTER TABLE notification_channels ADD COLUMN only_services text NOT NULL DEFAULT '{}';

ALTER TABLE subscribers ADD COLUMN language text NOT NULL DEFAULT '';

ALTER TABLE visitor_mails ADD COLUMN subjects text NOT NULL DEFAULT '{}';
ALTER TABLE visitor_mails ADD COLUMN bodies text NOT NULL DEFAULT '{}';
