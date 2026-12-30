-- The runs of the same work, in their order: the page Jobs asks which one ended last, and when the last good one was.
CREATE INDEX job_runs ON job (kind, unique_key, state, id);
