-- Who brought a file, also root and a token, which have no account: as job.actor.
ALTER TABLE import ADD COLUMN actor text COLLATE "C";

-- Nothing read it. The audit says who applied an import.
ALTER TABLE import DROP COLUMN applied_by;
