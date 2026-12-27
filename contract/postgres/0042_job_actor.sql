-- Who began a job, when that was root or a service token: neither has an account. NULL with created_by NULL: flo itself.
ALTER TABLE job ADD COLUMN actor text COLLATE "C";
