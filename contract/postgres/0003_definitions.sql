-- What people define: labels, groups, categories, tags, dashboards, investigations and alerts.
-- The content columns hold the JSON objects of the API with the same names (contract/openapi).

-- A name for ranges. It counts as a CSV entry.
CREATE TABLE label (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug text COLLATE "C" NOT NULL,
    note text NOT NULL DEFAULT '',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX label_slug_key ON label (slug) WHERE deleted_at IS NULL;

-- A prefix belongs to one label. A disabled label keeps its ranges.
CREATE TABLE label_range (
    prefix cidr PRIMARY KEY,
    label_id integer NOT NULL REFERENCES label
);

-- Enterprise, Internet, Internet business, Internet other, and what people add. builtin ones cannot be deleted; rest ones cannot be changed.
CREATE TABLE traffic_group (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug text COLLATE "C" NOT NULL,
    note text NOT NULL DEFAULT '',
    builtin boolean NOT NULL DEFAULT false,
    rest boolean NOT NULL DEFAULT false,
    list_order integer NOT NULL,
    includes jsonb NOT NULL DEFAULT '{}',
    excludes jsonb NOT NULL DEFAULT '{}',
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX traffic_group_slug_key ON traffic_group (slug) WHERE deleted_at IS NULL;

-- What the traffic is. The first category with a rule that matches wins. shipped is the rule set of this release, or NULL for a category that people made.
CREATE TABLE category (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug text COLLATE "C" NOT NULL,
    note text NOT NULL DEFAULT '',
    slot smallint NOT NULL DEFAULT 0 CHECK (slot BETWEEN 0 AND 8),
    list_order integer NOT NULL,
    shipped jsonb,
    CHECK (id <= 65535),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX category_slug_key ON category (slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX category_slot_key ON category (slot) WHERE deleted_at IS NULL AND slot > 0;

-- A mark that rules write on flows when they arrive.
CREATE TABLE tag (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug text COLLATE "C" NOT NULL,
    note text NOT NULL DEFAULT '',
    from_at timestamptz,
    to_at timestamptz,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX tag_slug_key ON tag (slug) WHERE deleted_at IS NULL;

-- A test of a category or a tag. A change ends the row and makes a new one: the number stands in flow records. tests is Rule of the API.
CREATE TABLE rule (
    number integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    category_id integer REFERENCES category,
    tag_id integer REFERENCES tag,
    place integer NOT NULL,
    tests jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz,
    CHECK ((category_id IS NULL) <> (tag_id IS NULL))
);
CREATE INDEX rule_category ON rule (category_id) WHERE ended_at IS NULL;
CREATE INDEX rule_tag ON rule (tag_id) WHERE ended_at IS NULL;

-- How often someone used a disabled thing: none for a day is a sign that it can go.
CREATE TABLE use_of_disabled (
    kind text COLLATE "C" NOT NULL,
    object_id bigint NOT NULL,
    day date NOT NULL,
    uses integer NOT NULL DEFAULT 1,
    PRIMARY KEY (kind, object_id, day)
);

-- A set of panels. Personal until it is shared. A built-in one has a key and no owner. flo-api adds and renews those at its
-- start from contract/dashboards.json, so each has an ID that a display token can name.
CREATE TABLE dashboard (
    id bigint GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    key text COLLATE "C" UNIQUE,
    owner_id bigint REFERENCES account,
    CHECK ((key IS NULL) <> (owner_id IS NULL)),
    shared boolean NOT NULL DEFAULT false,
    content jsonb NOT NULL,
    opened_at timestamptz,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
ALTER TABLE token ADD FOREIGN KEY (dashboard_id) REFERENCES dashboard;

-- Pinned charts with notes. content holds the pins with their answers.
CREATE TABLE investigation (
    id bigint GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    title text COLLATE "C" NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    ticket text COLLATE "C" NOT NULL DEFAULT '',
    owner_id bigint NOT NULL REFERENCES account,
    content jsonb NOT NULL,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);

-- A view behind a short code. The code opens nothing by itself: the reader signs in. Kept a year after it was last opened.
-- actor is who made it, as in audit: a token and root have no account.
CREATE TABLE share (
    code text COLLATE "C" PRIMARY KEY,
    account_id bigint REFERENCES account,
    token_id bigint REFERENCES token,
    actor text COLLATE "C" NOT NULL,
    at timestamptz NOT NULL DEFAULT now(),
    opened_at timestamptz,
    content jsonb NOT NULL
);

-- A file that the worker makes in the folder query.export_directory. Row and file are kept a day. All files together have
-- the limit query.export_total. actor is who asked, as in audit: only the same account, token or root gets the file.
CREATE TABLE export (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account_id bigint REFERENCES account,
    token_id bigint REFERENCES token,
    actor text COLLATE "C" NOT NULL,
    job_id bigint NOT NULL REFERENCES job,
    request jsonb NOT NULL,
    file_name text NOT NULL,
    rows bigint,
    bytes bigint,
    at timestamptz NOT NULL DEFAULT now()
);

-- restricted is true for a rule about watched or threat ranges: read-only accounts never see it or its alerts (D-26).
CREATE TABLE alert_rule (
    id integer GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    kind text COLLATE "C" NOT NULL CHECK (kind IN ('traffic', 'unusual', 'circuit', 'router', 'contact', 'fan-out')),
    restricted boolean NOT NULL DEFAULT false,
    severity text COLLATE "C" NOT NULL DEFAULT 'warning' CHECK (severity IN ('warning', 'critical')),
    content jsonb NOT NULL,
    CHECK (kind <> 'contact' OR restricted),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);

-- One cause. cause_key names it, so that a rule opens one alert for one cause. Closed ones are kept as long as the audit.
CREATE TABLE alert (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    rule_id integer NOT NULL REFERENCES alert_rule,
    cause_key text COLLATE "C" NOT NULL,
    restricted boolean NOT NULL,
    severity text COLLATE "C" NOT NULL,
    opened_at timestamptz NOT NULL,
    closed_at timestamptz,
    last_at timestamptz NOT NULL,
    title text NOT NULL,
    detail jsonb NOT NULL,
    seen_by bigint REFERENCES account,
    seen_at timestamptz
);
CREATE UNIQUE INDEX alert_open ON alert (rule_id, cause_key) WHERE closed_at IS NULL;
CREATE INDEX alert_at ON alert (opened_at DESC);

-- One message about an alert: that it opened or closed, by one way. After 5 tries it is given up, and error stays.
CREATE TABLE alert_message (
    alert_id bigint NOT NULL REFERENCES alert ON DELETE CASCADE,
    channel text COLLATE "C" NOT NULL CHECK (channel IN ('webhook', 'syslog')),
    about text COLLATE "C" NOT NULL CHECK (about IN ('opened', 'closed')),
    tries integer NOT NULL DEFAULT 0,
    sent_at timestamptz,
    error text,
    PRIMARY KEY (alert_id, channel, about)
);

-- Searches name single hosts, so they are logged. Kept as long as the audit.
CREATE TABLE search_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    account_id bigint REFERENCES account,
    text text NOT NULL
);
CREATE INDEX search_log_at ON search_log (at DESC);

-- Which pages people open, by day. No names. Nothing leaves the server. Only names on the list of the web app's pages are
-- counted, so nobody can fill the table, and no address gets into it. Kept as long as the audit.
CREATE TABLE page_view (
    day date NOT NULL,
    page text COLLATE "C" NOT NULL,
    views integer NOT NULL,
    PRIMARY KEY (day, page)
);
