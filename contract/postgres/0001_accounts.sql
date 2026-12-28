-- Accounts, and what every setting shares. docs/design/data-model.md lists the entities.
--
-- Rules of these tables:
--   * An ID is never used again. IDs of sites, routers, categories, tags and ranges also stand in flow
--     records. They start at 100: internal/model/numbers.go has the fixed ones below that. After an older copy of
--     this database is put back, internal/numbers raises every sequence above what the flow records already use.
--   * A thing that is deleted or disabled keeps its row, so old flows still have its name.
--   * revision grows with each change. A change names the revision that it started from.
--   * Text that is sorted or compared has COLLATE "C": no order depends on the server's settings.
--   * A secret that flo must use again is sealed (internal/secret): flo-api seals it with the public key, and only
--     flo-worker has the key that opens it.
--   * flo-worker removes old rows once a day. "Kept" below says how long.

-- A person who signs in. The first one is made by flo setup.
CREATE TABLE account (
    id bigint GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    sign_in text COLLATE "C" NOT NULL CHECK (sign_in ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    role text COLLATE "C" NOT NULL CHECK (role IN ('read-only', 'operator', 'admin')),
    password_hash text NOT NULL,
    password_changed_at timestamptz NOT NULL DEFAULT now(),
    must_change boolean NOT NULL DEFAULT false,
    last_sign_in timestamptz,
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
CREATE UNIQUE INDEX account_sign_in_key ON account (sign_in) WHERE deleted_at IS NULL;

-- A signed-in browser. Only a hash of the cookie is stored. The CSRF token has no column: it is HMAC-SHA256 of the text
-- "csrf" with the cookie as the key, as in vakr, so GET /session can give it again after each reload.
CREATE TABLE session (
    token_hash bytea PRIMARY KEY,
    account_id bigint REFERENCES account,
    display_token_id bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK ((account_id IS NULL) <> (display_token_id IS NULL))
);

-- A key for a program (service) or for a wall screen (display). Only its hash is stored. A display token opens the
-- wall page of one dashboard. It is no lock: through the routes with x-display it reads what a read-only account reads.
CREATE TABLE token (
    id bigint GENERATED ALWAYS AS IDENTITY (START WITH 100) PRIMARY KEY,
    kind text COLLATE "C" NOT NULL CHECK (kind IN ('service', 'display')),
    name text COLLATE "C" NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    role text COLLATE "C" NOT NULL CHECK (role IN ('read-only', 'operator', 'admin')),
    token_hash bytea NOT NULL UNIQUE,
    dashboard_id bigint,
    expires_at timestamptz NOT NULL,
    last_used_at timestamptz,
    CHECK (kind = 'service' OR role = 'read-only'),
    revision integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account,
    disabled_at timestamptz,
    disabled_by bigint REFERENCES account,
    deleted_at timestamptz
);
ALTER TABLE session ADD FOREIGN KEY (display_token_id) REFERENCES token;

-- Failed sign-ins, for the growing wait: for a name over all addresses (address ::), and for an address over all names
-- (sign_in ''). Kept a day, and 100,000 rows at most: the oldest go first.
CREATE TABLE sign_in_failure (
    sign_in text COLLATE "C" NOT NULL,
    address inet NOT NULL,
    failures integer NOT NULL DEFAULT 1,
    last_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sign_in, address)
);

-- Who changed or opened what. Nothing changes or removes a row before the option retention.audit_days.
CREATE TABLE audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    account_id bigint REFERENCES account,
    actor text COLLATE "C" NOT NULL,
    address inet,
    action text COLLATE "C" NOT NULL,
    kind text COLLATE "C" NOT NULL,
    object_id text COLLATE "C",
    name text,
    before jsonb,
    after jsonb,
    reason text
);
CREATE INDEX audit_at ON audit (at DESC);
CREATE INDEX audit_object ON audit (kind, object_id, at DESC);

-- Every saved content of a label, group, category, tag, organization, dashboard or investigation. Restoring one saves its content again. Kept: the last 50 of each thing.
CREATE TABLE object_version (
    kind text COLLATE "C" NOT NULL,
    object_id bigint NOT NULL,
    revision integer NOT NULL,
    at timestamptz NOT NULL DEFAULT now(),
    account_id bigint REFERENCES account,
    content jsonb NOT NULL,
    PRIMARY KEY (kind, object_id, revision)
);

-- Each published settings file. The collector loads the newest one. file is model.Settings, compressed with gzip; the last 50 keep theirs.
-- Whoever publishes takes one lock (pg_advisory_xact_lock), adds the row and commits. Then it takes the lock again and puts settings.json in
-- place, unless a newer version is there: so 57 never lands after 58, and flod never gets what nobody saved. Each minute flo-worker compares the file with the newest row, and writes it again when it differs.
CREATE TABLE settings_version (
    version integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    account_id bigint REFERENCES account,
    actor text COLLATE "C" NOT NULL,
    summary text NOT NULL,
    restores integer REFERENCES settings_version,
    file bytea
);

-- Choices that an admin makes on a page and not in /etc/flo: the order of the sources, the default SNMP credential, links to the other tools, where alerts go. A secret in value is sealed, as base64.
CREATE TABLE setting (
    name text COLLATE "C" PRIMARY KEY,
    value jsonb NOT NULL,
    revision integer NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account
);

-- Work that nobody waits for. The worker takes a row with FOR UPDATE SKIP LOCKED and keeps beat_at new. A job whose beat is older than a minute starts again, so every job must be safe to repeat.
-- After 3 attempts it is failed instead, and error says that the worker stopped each time: a job that uses up the memory
-- must not stop everything else for ever. Kept 30 days after its end, and for a job that repeats, the last good one too.
CREATE TABLE job (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text COLLATE "C" NOT NULL,
    input jsonb NOT NULL DEFAULT '{}',
    state text COLLATE "C" NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'running', 'done', 'failed', 'cancelled')),
    progress real NOT NULL DEFAULT 0,
    result jsonb,
    error text,
    unique_key text COLLATE "C",
    run_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by bigint REFERENCES account,
    started_at timestamptz,
    beat_at timestamptz,
    ended_at timestamptz
);
CREATE INDEX job_next ON job (run_at) WHERE state = 'waiting';
CREATE UNIQUE INDEX job_once ON job (kind, unique_key) WHERE state IN ('waiting', 'running');
