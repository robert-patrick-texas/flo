-- What flo-worker keeps about its alerts beside the first tables.

-- When a rule was judged last, and why it could not be judged. checked_to is the end of the flows that it saw: after a stop of
-- the worker, a rule about contact looks back to there. A rule without a row was never judged.
CREATE TABLE alert_check (
    rule_id integer PRIMARY KEY REFERENCES alert_rule ON DELETE CASCADE,
    checked_at timestamptz NOT NULL,
    checked_to timestamptz,
    problem text
);

-- A message that did not get through is tried again later, and is given up an hour after created_at. tried_at holds each try:
-- the limit of an hour counts them all.
ALTER TABLE alert_message ADD COLUMN created_at timestamptz NOT NULL DEFAULT now(), ADD COLUMN next_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN tried_at timestamptz[] NOT NULL DEFAULT '{}';
CREATE INDEX alert_message_waiting ON alert_message (next_at) WHERE sent_at IS NULL;
CREATE INDEX alert_message_created ON alert_message (created_at);
CREATE INDEX alert_rule_id ON alert (rule_id, opened_at DESC);
