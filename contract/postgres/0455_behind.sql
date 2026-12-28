-- A site can lie behind the firewall of another one, such as a DMZ or the people on a VPN (docs/DECISIONS.md, D-64). What comes from its
-- addresses then counts at the routers of that other site, on an interface with the role firewall. NULL as a rule.
--
-- A site that others lie behind lies behind none itself: internal/settings holds that, and the check here only the simplest part.
ALTER TABLE site ADD COLUMN behind_id integer REFERENCES site CHECK (behind_id <> id);
CREATE INDEX site_behind ON site (behind_id) WHERE behind_id IS NOT NULL;
