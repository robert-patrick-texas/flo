-- Proposals about where an interface is measured (docs/DECISIONS.md, D-78) that an admin turned down. flo works out the proposals from the flow
-- records each time, so only a refusal is stored. It holds for one way of measuring, as long as the interface has the role of then.
CREATE TABLE measured_refused (
    interface_id integer PRIMARY KEY REFERENCES interface ON DELETE CASCADE,
    measured text COLLATE "C" NOT NULL CHECK (measured IN ('arriving', 'leaving')),
    role text COLLATE "C" NOT NULL,
    refused_at timestamptz NOT NULL DEFAULT now(),
    refused_by bigint REFERENCES account
);
