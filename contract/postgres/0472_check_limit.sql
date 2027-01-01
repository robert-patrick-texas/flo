-- The numbers by which flo judges a new router and a tunnel, where an admin changed them (docs/DECISIONS.md, D-84). internal/model/limits.go has all
-- of them, with those that flo comes with. NULL is such a number again: the row stays, so that the sum of all revisions only grows. That sum is the
-- revision of the whole list.
CREATE TABLE check_limit (
    key text COLLATE "C" PRIMARY KEY,
    value integer,
    revision integer NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES account
);
