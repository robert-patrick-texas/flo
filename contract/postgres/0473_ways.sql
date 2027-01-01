-- A site can lie behind the firewalls of several others (docs/DECISIONS.md, D-85), such as the people of a service who come in at the nearest
-- gateway. Its first gateway has the place 1: a flod of the release before knows only that one. internal/settings holds that no gateway lies
-- behind another one itself, and that a site has 8 at most.
CREATE TABLE site_gateway (
    site_id integer NOT NULL REFERENCES site,
    gateway_id integer NOT NULL REFERENCES site,
    place integer NOT NULL,
    PRIMARY KEY (site_id, gateway_id),
    UNIQUE (site_id, place),
    CHECK (site_id <> gateway_id)
);
CREATE INDEX site_gateway_gateway ON site_gateway (gateway_id);
INSERT INTO site_gateway (site_id, gateway_id, place) SELECT id, behind_id, 1 FROM site WHERE behind_id IS NOT NULL;
ALTER TABLE site DROP COLUMN behind_id;

-- An interface with the role hosts or cloud can count only what comes from some sites (D-86), where traffic crosses it that has counted already.
-- Empty: any source counts. Numbers of sites, 50 at most. They are a column, as the addresses are: a version of the settings keeps both with the role.
ALTER TABLE interface ADD COLUMN only_sites integer[] NOT NULL DEFAULT '{}';
