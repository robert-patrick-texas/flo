-- What flo-worker needs beside the first tables.

-- When a job that repeats ran last, and the last good one of each.
CREATE INDEX job_kind ON job (kind, created_at DESC);

-- replace: rows that are not in the file are removed (ImportInput of the API). hold: a person asked to look first.
ALTER TABLE import ADD COLUMN replace boolean NOT NULL DEFAULT false, ADD COLUMN hold boolean NOT NULL DEFAULT false;
CREATE INDEX import_waiting ON import (id) WHERE state = 'checking';
