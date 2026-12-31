-- Enterprise servers: names for addresses and ports inside the enterprise (docs/DECISIONS.md, D-72 to D-74). A server that is deleted is gone:
-- the audit has it. A name in other letters, or with other signs between its words, is the same name: the search types it as its slug.
CREATE TABLE server (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    slug text COLLATE "C" NOT NULL,
    note text NOT NULL DEFAULT '',
    from_at timestamptz,
    to_at timestamptz,
    counted_since timestamptz,
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    CHECK (from_at < to_at)
);
CREATE UNIQUE INDEX server_slug_key ON server (slug);

-- The flow database has the numbers of servers for as long as it keeps their traffic. A release without servers can stand between two that have
-- them, and it brings its own settings database: this file then runs a second time, and the first server would get a number with the traffic of
-- another one. So the numbers begin at the seconds since 2026, which fit until 2094. 5,000 servers take the numbers of 83 minutes: only a second
-- update within that time could give one of them again.
SELECT setval(pg_get_serial_sequence('server', 'id'), greatest(100, extract(epoch FROM now() - timestamptz '2026-01-01Z'))::integer, false);

-- An address or a range of a server. One that has another address outside the firewall is in published_server. Empty ports: all.
CREATE TABLE server_entry (
    server_id integer NOT NULL REFERENCES server ON DELETE CASCADE,
    range cidr NOT NULL,
    protocol smallint NOT NULL,
    ports int4multirange NOT NULL,
    public boolean NOT NULL,
    PRIMARY KEY (server_id, range, protocol, ports)
);
CREATE INDEX server_entry_range ON server_entry (range);

-- Each public address belongs to the server with its name. None: it has ended, and so has its server.
ALTER TABLE published_server ADD COLUMN server_id integer REFERENCES server ON DELETE SET NULL;
CREATE INDEX published_server_server ON published_server (server_id);
CREATE INDEX published_server_public ON published_server (public_address);

-- The slug is that of internal/model. What a person ended is a server that has ended. What a file or a firewall brought, and has ended, is gone.
WITH named AS (
    SELECT p.*, coalesce(nullif(trim(BOTH '-' FROM regexp_replace(lower(p.name COLLATE pg_c_utf8), '[\x01-\x2f\x3a-\x60\x7b-\x7f]+', '-', 'g')), ''), 'server-' || p.id) COLLATE "C" AS slug,
        NOT upper_inf(p.valid) AND upper(p.valid) <= now() AS ended
    FROM published_server p WHERE p.deleted_at IS NULL
), made AS (
    INSERT INTO server (name, slug, to_at, source, created_at, updated_at, updated_by)
    SELECT (array_agg(name ORDER BY ended, id))[1], slug, CASE WHEN bool_and(ended) THEN max(upper(valid)) END,
        CASE WHEN bool_or(source = 'flo') THEN 'flo' ELSE min(source) END, min(created_at), max(updated_at), (array_agg(updated_by ORDER BY updated_at DESC, id))[1]
    FROM named GROUP BY slug HAVING NOT bool_and(ended) OR bool_or(source = 'flo') ORDER BY min(id)
    RETURNING id, slug
)
UPDATE published_server p SET server_id = made.id FROM made JOIN named ON named.slug = made.slug WHERE p.id = named.id;

-- All that a server has, in one form. held: flo let nobody else have it. An address that only an import publishes is not, unless it lies in an entry
-- of the same server that is. shown: it is in the form of the server. A public address that ended before its server is not there any more.
CREATE VIEW server_part AS
    SELECT e.server_id, e.range, e.protocol, e.ports, CASE WHEN e.public THEN 'same' ELSE 'no' END COLLATE "C" AS public, NULL::inet AS public_address, NULL::integer AS public_port,
        tstzrange(s.from_at, s.to_at) AS valid, s.source, true AS held, true AS shown
    FROM server_entry e JOIN server s ON s.id = e.server_id
    UNION ALL
    SELECT p.server_id, a.range, p.protocol, a.ports, 'other', p.public_address, p.public_port, p.valid, p.source,
        p.source = 'flo' OR EXISTS (SELECT FROM server_entry e WHERE e.server_id = p.server_id AND e.range = a.range AND e.protocol = p.protocol AND isempty(e.ports) = isempty(a.ports) AND e.ports @> a.ports),
        upper_inf(p.valid) OR upper(p.valid) > now() OR upper(p.valid) IS NOT DISTINCT FROM s.to_at
    FROM published_server p JOIN server s ON s.id = p.server_id
        CROSS JOIN LATERAL (SELECT p.server_address::cidr, CASE WHEN p.server_port = 0 THEN '{}' ELSE int4multirange(int4range(p.server_port, p.server_port + 1)) END) a (range, ports)
    WHERE p.deleted_at IS NULL;

-- A number that grows with each change of a server, in the transaction of the change: so every program sees that its table is old. A statement that
-- touches no row is no change. One transaction counts once: an import changes thousands of rows, and each new version of this row would make the
-- next one slower.
CREATE TABLE server_change (number bigint NOT NULL, changed_by xid8);
INSERT INTO server_change VALUES (1);
CREATE FUNCTION server_changes() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
    UPDATE server_change SET number = number + 1, changed_by = pg_current_xact_id() WHERE changed_by IS DISTINCT FROM pg_current_xact_id();
    RETURN NULL;
END $$;
CREATE TRIGGER server_changes AFTER INSERT OR UPDATE OR DELETE ON server FOR EACH ROW EXECUTE FUNCTION server_changes();
CREATE TRIGGER server_changes AFTER INSERT OR UPDATE OR DELETE ON server_entry FOR EACH ROW EXECUTE FUNCTION server_changes();
CREATE TRIGGER server_changes AFTER INSERT OR UPDATE OR DELETE ON published_server FOR EACH ROW EXECUTE FUNCTION server_changes();
