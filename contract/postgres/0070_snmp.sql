-- When flo last asked a router for its interfaces over SNMP, also when it got no answer: router.discovered_at is the last good
-- answer. The next question is due by these. failures counts those in a row. addressed is true once the router told addresses:
-- from then on, an answer without any means that it has none.
CREATE TABLE router_asked (
    router_id integer PRIMARY KEY REFERENCES router,
    at timestamptz NOT NULL,
    failures integer NOT NULL DEFAULT 0,
    addressed boolean NOT NULL DEFAULT false
);
