-- What arrives on an interface can be measured where it leaves the router, such as on the LANs (docs/DECISIONS.md, D-66). Then the records that
-- the router makes as such traffic leaves count, and those of its arrival do not.
ALTER TABLE interface ADD COLUMN measured text COLLATE "C" NOT NULL DEFAULT 'arriving' CHECK (measured IN ('arriving', 'leaving'));
