-- What limits the flow data, and what takes the space (model.CollectorMinute). limit_by is the option retention.* that is nearest to its end:
-- disk_percent, disk_free or max_size. Empty: the minute was not measured, as each one from before these columns. Then the others say nothing.
ALTER TABLE collector_1m
    ADD COLUMN IF NOT EXISTS limit_by LowCardinality(String) DEFAULT '',
    ADD COLUMN IF NOT EXISTS limit_bytes UInt64 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS limit_used UInt64 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS record_bytes UInt64 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS summary_bytes UInt64 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS record_days UInt16 DEFAULT 0;
