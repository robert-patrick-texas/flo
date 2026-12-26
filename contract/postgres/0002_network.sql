-- The network: places, routers, address ranges and their sources.

-- For "no two interfaces of a router with one index at one time". It is a trusted extension: the owner of the
-- database may add it. It comes with the package postgresql-19.
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- A region holds sites. It is looked up when a query runs, so a site that moves takes its past along.
CREATE TABLE region (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    code text COLLATE "C",
    hirdir_id text COLLATE "C",
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX region_name_key ON region (name) WHERE deleted_at IS NULL;

-- A place. Its code is what people type and what a CSV names.
CREATE TABLE site (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    code text COLLATE "C" NOT NULL CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$'),
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    region_id integer REFERENCES region,
    kind text COLLATE "C" NOT NULL DEFAULT 'field' CHECK (kind IN ('field', 'data-center', 'gateway')),
    latitude double precision CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision CHECK (longitude BETWEEN -180 AND 180),
    hirdir_id text COLLATE "C",
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    CHECK ((latitude IS NULL) = (longitude IS NULL)),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX site_code_key ON site (upper(code)) WHERE deleted_at IS NULL;

-- A spot inside a site, such as a room. Information only.
CREATE TABLE location (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    site_id integer NOT NULL REFERENCES site,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);

-- How to ask a router. secrets is sealed: only flo-worker can open it, and no route gives it back.
CREATE TABLE snmp_credential (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    version text COLLATE "C" NOT NULL CHECK (version IN ('v2c', 'v3')),
    user_name text COLLATE "C",
    level text COLLATE "C" CHECK (level IN ('noAuthNoPriv', 'authNoPriv', 'authPriv')),
    auth_protocol text COLLATE "C",
    priv_protocol text COLLATE "C",
    secrets bytea NOT NULL,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX snmp_credential_name_key ON snmp_credential (name) WHERE deleted_at IS NULL;

-- A router that may send flows. A waiting sender has no row: ClickHouse has it (sender_1m), until an admin accepts or ignores it. An ignored one has a row without name and site.
-- interfaces_from = snmp without a credential of its own takes the default one (setting). Without a default nothing is asked,
-- and discover_error says "no credential yet" (P-06).
CREATE TABLE router (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    state text COLLATE "C" NOT NULL DEFAULT 'accepted' CHECK (state IN ('accepted', 'ignored', 'retired')),
    name text COLLATE "C",
    address inet NOT NULL,
    site_id integer REFERENCES site,
    location_id integer REFERENCES location,
    position text COLLATE "C" NOT NULL DEFAULT '' CHECK (position IN ('', 'site-core', 'site-edge', 'hub', 'cloud-edge', 'inside', 'internet-edge')),
    interfaces_from text COLLATE "C" NOT NULL DEFAULT 'router' CHECK (interfaces_from IN ('vakr', 'snmp', 'router', 'csv')),
    snmp_address inet,
    snmp_credential_id integer REFERENCES snmp_credential,
    hirdir_id text COLLATE "C",
    vakr_id text COLLATE "C",
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    note text NOT NULL DEFAULT '',
    discovered_at timestamptz,
    discover_error text,
    CHECK (state = 'ignored' OR (name IS NOT NULL AND site_id IS NOT NULL)),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX router_address_key ON router (address) WHERE deleted_at IS NULL AND state <> 'retired';
CREATE UNIQUE INDEX router_name_key ON router (name) WHERE deleted_at IS NULL;

-- An interface keeps its row while its index changes. An index that flows name and nothing else does gets a
-- row too, with the name if3 for index 3, so that a person can give it a role. addresses holds its own ones, link-local and
-- shared ones (HSRP, VRRP) too: without them two routers of one site can count a packet twice.
CREATE TABLE interface (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    router_id integer NOT NULL REFERENCES router,
    name text COLLATE "C" NOT NULL,
    description text NOT NULL DEFAULT '',
    speed bigint,
    role text COLLATE "C" NOT NULL DEFAULT 'not-set' CHECK (role IN ('not-set', 'hosts', 'cloud', 'firewall', 'wan', 'router', 'outside', 'unused', 'tunnel')),
    suggested_role text COLLATE "C",
    class text COLLATE "C" NOT NULL DEFAULT '',
    addresses inet[] NOT NULL DEFAULT '{}',
    source text COLLATE "C" NOT NULL DEFAULT 'router',
    seen_at timestamptz,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX interface_router_id_name_key ON interface (router_id, name) WHERE deleted_at IS NULL;

-- Which index an interface had, and when. PostgreSQL refuses two interfaces of a router with one index at one time.
CREATE TABLE interface_index (
    interface_id integer NOT NULL REFERENCES interface,
    router_id integer NOT NULL REFERENCES router,
    index bigint NOT NULL CHECK (index BETWEEN 1 AND 4294967295),
    valid tstzrange NOT NULL,
    EXCLUDE USING gist (router_id WITH =, index WITH =, valid WITH &&)
);

-- A line of a carrier. Use is measured against its rate, never against the speed of the port.
CREATE TABLE circuit (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    carrier text COLLATE "C" NOT NULL DEFAULT '',
    interface_id integer REFERENCES interface,
    rate_in bigint NOT NULL CHECK (rate_in > 0),
    rate_out bigint NOT NULL CHECK (rate_out > 0),
    backup boolean NOT NULL DEFAULT false,
    internet boolean NOT NULL DEFAULT false,
    hirdir_id text COLLATE "C",
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX circuit_name_key ON circuit (name) WHERE deleted_at IS NULL;

-- A business unit, a tenant or a partner. CSV files name it by its code.
CREATE TABLE organization (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    code text COLLATE "C" NOT NULL CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$'),
    name text COLLATE "C" NOT NULL,
    parent_id integer REFERENCES organization,
    CHECK (parent_id <> id),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX organization_code_key ON organization (lower(code)) WHERE deleted_at IS NULL;

-- Where data comes from: a person or a CSV, and each connected system. secrets is sealed like those of SNMP.
CREATE TABLE source (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    kind text COLLATE "C" NOT NULL CHECK (kind IN ('csv', 'infoblox', 'hirdir', 'vakr', 'provider', 'as-data', 'palo-alto')),
    name text COLLATE "C" NOT NULL,
    address text NOT NULL DEFAULT '',
    user_name text,
    options jsonb NOT NULL DEFAULT '{}',
    secrets bytea,
    secret_expires_at timestamptz,
    every_minutes integer NOT NULL DEFAULT 60 CHECK (every_minutes BETWEEN 5 AND 43200),
    last_good_at timestamptz,
    last_run_at timestamptz,
    last_error text,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX source_name_key ON source (name) WHERE deleted_at IS NULL;

-- What one source says of one prefix. Blank is NULL: the next source decides. The word none is the text none. The merged table is made from these at each publish.
-- The classes watched and threat are never here: an import writes those rows to watch_range.
CREATE TABLE range_entry (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_id integer NOT NULL REFERENCES source,
    prefix cidr NOT NULL,
    site text COLLATE "C",
    scope text COLLATE "C" CHECK (scope IN ('none', 'private', 'registered-internal', 'registered-no-nat', 'firewall-nat', 'internet')),
    class text COLLATE "C" CHECK (class !~ '(watched|threat)'),
    organization text COLLATE "C",
    function text COLLATE "C",
    tags jsonb,
    overrule text COLLATE "C" CHECK (overrule IN ('fields', 'all')),
    expires date,
    owner text,
    reason text,
    origin text COLLATE "C",
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    UNIQUE (source_id, prefix)
);

-- Watched and threat ranges (D-26). They rank with CSV, and no overrule hides them. A CSV of ranges can also
-- name these classes: the import writes those rows here, with source csv and the name of the file as owner, so that this
-- list is whole. Every view and every change goes to the audit.
CREATE TABLE watch_range (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    prefix cidr NOT NULL,
    class text COLLATE "C" NOT NULL CHECK (class IN ('watched', 'threat')),
    owner text NOT NULL,
    reason text NOT NULL,
    expires date,
    source text COLLATE "C" NOT NULL DEFAULT 'flo' CHECK (source IN ('flo', 'csv')),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX watch_range_prefix_key ON watch_range (prefix, class) WHERE deleted_at IS NULL;

-- The number of each prefix that was ever published, and of each provider list. Never used again: a prefix that comes back
-- gets a new row. A row with ended_at stays in the published settings, as Range.Ended, for as long as the longest summary is
-- kept.
CREATE TABLE range_number (
    number integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    prefix cidr,
    provider_id integer,
    since timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz,
    rebuilt_from timestamptz,
    CHECK ((prefix IS NULL) <> (provider_id IS NULL))
);
CREATE UNIQUE INDEX range_number_prefix_key ON range_number (prefix) WHERE ended_at IS NULL;

-- A published address list, such as Microsoft 365. left_out and added are the changes made here; the published copy stays as it came.
CREATE TABLE provider (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    slug text COLLATE "C" NOT NULL,
    source_id integer REFERENCES source,
    list_order integer NOT NULL DEFAULT 100,
    prefixes cidr[] NOT NULL DEFAULT '{}',
    added cidr[] NOT NULL DEFAULT '{}',
    left_out cidr[] NOT NULL DEFAULT '{}',
    fetched_at timestamptz,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX provider_slug_key ON provider (slug) WHERE deleted_at IS NULL;
ALTER TABLE range_number ADD FOREIGN KEY (provider_id) REFERENCES provider;

-- Two sources that disagree. The ranking has picked one; a person may look. Kept while
-- the two still disagree.
CREATE TABLE conflict (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text COLLATE "C" NOT NULL,
    object text COLLATE "C" NOT NULL,
    field text COLLATE "C" NOT NULL,
    winner_source text COLLATE "C" NOT NULL,
    winner_value text,
    loser_source text COLLATE "C" NOT NULL,
    loser_value text,
    masked boolean NOT NULL DEFAULT false,
    first_at timestamptz NOT NULL DEFAULT now(),
    accepted_at timestamptz,
    accepted_by bigint REFERENCES account,
    UNIQUE (kind, object, field, loser_source)
);

-- One file or one run of a source: what it would change, and what it changed. plan is ImportPlan of the API.
-- Kept as long as the audit, but content and plan only for the last 20 of each source and kind: a content can be 32 MB.
CREATE TABLE import (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text COLLATE "C" NOT NULL,
    source_id integer REFERENCES source,
    name text NOT NULL,
    content bytea,
    state text COLLATE "C" NOT NULL DEFAULT 'checking' CHECK (state IN ('checking', 'refused', 'planned', 'applied', 'rolled-back', 'dropped')),
    plan jsonb,
    needs_approval text,
    at timestamptz NOT NULL DEFAULT now(),
    account_id bigint REFERENCES account,
    applied_at timestamptz,
    applied_by bigint REFERENCES account,
    settings_version integer REFERENCES settings_version
);

-- A server that people outside reach through the firewall. Older flows keep the older mapping.
CREATE TABLE published_server (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL,
    protocol smallint NOT NULL,
    public_address inet NOT NULL,
    public_port integer NOT NULL CHECK (public_port BETWEEN 0 AND 65535),
    server_address inet NOT NULL,
    server_port integer NOT NULL CHECK (server_port BETWEEN 0 AND 65535),
    site_id integer REFERENCES site,
    valid tstzrange NOT NULL DEFAULT tstzrange(now(), NULL),
    source text COLLATE "C" NOT NULL DEFAULT 'flo',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);

-- Names from reverse DNS, for enterprise addresses only (P-09).
CREATE TABLE host_name (
    address inet PRIMARY KEY,
    name text COLLATE "C",
    looked_up_at timestamptz NOT NULL
);
CREATE INDEX host_name_name ON host_name (name text_pattern_ops);

-- Names of AS numbers, from the AS data file.
CREATE TABLE as_name (
    asn bigint PRIMARY KEY,
    name text COLLATE "C" NOT NULL
);
