-- Two ways lead out of these tables, and no other: the option retention.audit_days, and flo audit clear (docs/DECISIONS.md, D-31). What
-- 0001_accounts.sql says of the audit is older than the second one. An entry with the action cleared says who cleared what: only the
-- option removes it.
COMMENT ON TABLE audit IS 'Who changed or opened what. Rows go after retention.audit_days, or by flo audit clear. An entry with the action cleared goes only by the option.';
COMMENT ON TABLE search_log IS 'Who searched for what. Rows go after retention.audit_days, or by flo audit clear.';
