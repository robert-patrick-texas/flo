-- What the settings store needs beside the first tables.

-- The rows that a version was made from, compressed with gzip, so that an admin can go back to it: file has the merged
-- ranges, and not which source said what. The last 50 keep theirs, like file.
ALTER TABLE settings_version ADD COLUMN source bytea;

-- For "which entries hold this address?".
CREATE INDEX range_entry_prefix ON range_entry USING gist (prefix inet_ops);
CREATE INDEX label_range_label ON label_range (label_id);
CREATE INDEX interface_index_interface ON interface_index (interface_id);
CREATE INDEX session_account ON session (account_id);
