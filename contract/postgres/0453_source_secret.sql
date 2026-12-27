-- Nothing ever wrote it. flo asks vakr itself when its token ends, at each run, and warns ten days before.
ALTER TABLE source DROP COLUMN secret_expires_at;
