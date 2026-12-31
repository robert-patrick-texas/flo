-- The kind of alert rule "reached": the Internet reached a server that is not marked as public (docs/DECISIONS.md, D-76).
ALTER TABLE alert_rule DROP CONSTRAINT alert_rule_kind_check;
ALTER TABLE alert_rule ADD CONSTRAINT alert_rule_kind_check CHECK (kind IN ('traffic', 'unusual', 'circuit', 'router', 'contact', 'fan-out', 'reached'));
