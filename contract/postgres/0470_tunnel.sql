-- VPNs, zero trust services and partners (docs/DECISIONS.md, D-81): a connection has one inside and one tunnel or several. A connection that is
-- deleted is gone: the audit has it.
CREATE TABLE connection (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    kind text COLLATE "C" NOT NULL CHECK (kind IN ('vpn', 'zero-trust', 'partner')),
    -- The inside: a site that lies behind a firewall, or ranges.
    site_id integer REFERENCES site,
    ranges cidr[] NOT NULL DEFAULT '{}',
    hides boolean NOT NULL DEFAULT false,
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    CHECK (site_id IS NULL OR ranges = '{}')
);
CREATE UNIQUE INDEX connection_name_key ON connection ((casefold(name COLLATE pg_c_utf8) COLLATE "C"));

-- other_end and provider_id are both empty where anybody can be at the other end. ports has texts such as udp/10000.
CREATE TABLE tunnel (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    connection_id integer NOT NULL REFERENCES connection ON DELETE CASCADE,
    place integer NOT NULL,
    outside inet[] NOT NULL CHECK (outside <> '{}'),
    other_end cidr[] NOT NULL DEFAULT '{}',
    provider_id integer REFERENCES provider,
    ends_at_id integer REFERENCES site,
    use text COLLATE "C" NOT NULL DEFAULT 'any' CHECK (use IN ('any', 'main', 'backup')),
    ports text[] COLLATE "C" NOT NULL DEFAULT '{}'
);
CREATE INDEX tunnel_connection ON tunnel (connection_id, place);

-- The flow database has the numbers of tunnels for as long as it keeps their traffic. As for the servers (0460_servers.sql), the numbers begin at
-- the seconds since 2026: a release that does not know tunnels can stand between two that do, and this file then runs a second time.
SELECT setval(pg_get_serial_sequence('tunnel', 'id'), greatest(100, extract(epoch FROM now() - timestamptz '2026-01-01Z'))::integer, false);
