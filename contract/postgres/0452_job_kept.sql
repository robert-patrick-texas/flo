-- What a job that begins again must know of its last try. A rebuild keeps how many records of each day it changed.
ALTER TABLE job ADD COLUMN kept jsonb NOT NULL DEFAULT '{}';
