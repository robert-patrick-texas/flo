-- What a read-only account does not see (docs/DECISIONS.md, P-17).

-- Only the list of watched and threat ranges names this prefix, or did when the range ended: Range.WatchOnly.
ALTER TABLE range_number ADD COLUMN watch_only boolean NOT NULL DEFAULT false;

-- The selection of the dashboard names such a range, or the class watched or threat. As for alert_rule.
ALTER TABLE dashboard ADD COLUMN restricted boolean NOT NULL DEFAULT false;
