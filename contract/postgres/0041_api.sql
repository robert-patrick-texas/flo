-- What flo-api needs beside the first tables.

-- Who searched, as in audit: a token and root have no account.
ALTER TABLE search_log ADD COLUMN actor text COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE search_log ALTER COLUMN actor DROP DEFAULT;

-- The files of one person, and those that a day has passed over.
CREATE INDEX export_at ON export (at);
