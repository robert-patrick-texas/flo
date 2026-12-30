-- A list sorts its text as the pages do in the browser (web/src/lib/table/sort.ts): S2 before S10, and small and capital letters as one. The
-- collation is flo's own, so no setting of the server or of the database changes that order. testdata/sort-words.json holds it for both.
-- No index has it: a new version of ICU can change the order, and then an index with the old one leaves out rows.
CREATE COLLATION flo_natural (provider = icu, locale = 'en-u-kn-ks-level1', deterministic = false);

-- The list of interfaces looks up the circuit of each one, and the lists of sites and of organizations count their ranges.
CREATE INDEX circuit_interface ON circuit (interface_id) WHERE deleted_at IS NULL;
CREATE INDEX range_entry_site ON range_entry (upper(site));
CREATE INDEX range_entry_organization ON range_entry (lower(organization));
