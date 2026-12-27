-- When flo last asked a router for its interfaces over SNMP, also when it got no answer: router.discovered_at is the last good
-- answer. The next question is due by these. failures counts those in a row.
CREATE TABLE router_asked (
    router_id integer PRIMARY KEY REFERENCES router,
    at timestamptz NOT NULL,
    failures integer NOT NULL DEFAULT 0
);
