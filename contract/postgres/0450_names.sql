-- A name in another case is the same name: the search and the command line read it so (SameName in internal/settings). casefold with
-- pg_c_utf8 is a part of PostgreSQL, and the same on every server. Of names that are one now, the later ones get their number.

UPDATE region x SET name = left(name, 100) || ' (' || id || ')' WHERE deleted_at IS NULL
    AND EXISTS (SELECT FROM region o WHERE o.deleted_at IS NULL AND o.id < x.id AND casefold(o.name COLLATE pg_c_utf8) = casefold(x.name COLLATE pg_c_utf8));
DROP INDEX region_name_key;
CREATE UNIQUE INDEX region_name_key ON region ((casefold(name COLLATE pg_c_utf8) COLLATE "C")) WHERE deleted_at IS NULL;

UPDATE router x SET name = name || ' (' || id || ')' WHERE deleted_at IS NULL
    AND EXISTS (SELECT FROM router o WHERE o.deleted_at IS NULL AND o.id < x.id AND casefold(o.name COLLATE pg_c_utf8) = casefold(x.name COLLATE pg_c_utf8));
DROP INDEX router_name_key;
CREATE UNIQUE INDEX router_name_key ON router ((casefold(name COLLATE pg_c_utf8) COLLATE "C")) WHERE deleted_at IS NULL;

UPDATE circuit x SET name = name || ' (' || id || ')' WHERE deleted_at IS NULL
    AND EXISTS (SELECT FROM circuit o WHERE o.deleted_at IS NULL AND o.id < x.id AND casefold(o.name COLLATE pg_c_utf8) = casefold(x.name COLLATE pg_c_utf8));
DROP INDEX circuit_name_key;
CREATE UNIQUE INDEX circuit_name_key ON circuit ((casefold(name COLLATE pg_c_utf8) COLLATE "C")) WHERE deleted_at IS NULL;
