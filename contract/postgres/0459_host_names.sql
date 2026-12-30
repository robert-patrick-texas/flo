-- Names that a person or a file gave to hosts. They win over what a name server says, for any address: flo asks nobody about these. host_name
-- stays what it was, the answers of the name servers. A row that is deleted is gone: the audit has it, and the looked-up name shows again.
CREATE SEQUENCE host_name_id;
CREATE TABLE given_name (
    id bigint PRIMARY KEY DEFAULT nextval('host_name_id'),
    address inet NOT NULL UNIQUE,
    name text COLLATE "C" NOT NULL,
    source text COLLATE "C" NOT NULL DEFAULT 'flo' CHECK (source IN ('flo', 'csv')),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account
);

-- A search takes the first names that begin with a text, from both tables. In this order it stops at the last one that it needs.
CREATE INDEX given_name_name ON given_name (name, address);
DROP INDEX host_name_name;
CREATE INDEX host_name_name ON host_name (name, address);

-- One list shows both, so no two rows of the two tables have the same ID.
ALTER TABLE host_name ADD COLUMN id bigint NOT NULL DEFAULT nextval('host_name_id');
CREATE UNIQUE INDEX host_name_id_key ON host_name (id);

-- The name of each address, by the columns of given_name. The source dns is a name server.
CREATE VIEW name_of_host AS
    SELECT id, address, name, source, revision, updated_at, updated_by FROM given_name
    UNION ALL
    SELECT id, address, name, 'dns', NULL, looked_up_at, NULL FROM host_name h
    WHERE name IS NOT NULL AND NOT EXISTS (SELECT FROM given_name g WHERE g.address = h.address);
