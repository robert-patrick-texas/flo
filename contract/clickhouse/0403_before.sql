-- Some routers name the start of the whole flow in each record of a long one. before_ms is how much of that time the record before covers:
-- the amounts are of the time after it. 0 as a rule. from_ms repeats model.Record.Span.
ALTER TABLE flow ADD COLUMN IF NOT EXISTS before_ms Int64 DEFAULT 0 CODEC(ZSTD(1)) AFTER clock;
ALTER TABLE flow MODIFY COLUMN from_ms Int64 ALIAS greatest(toUnixTimestamp64Milli(start) + before_ms + clock_shift, greatest(toUnixTimestamp64Milli(start), toUnixTimestamp64Milli(end)) + clock_shift - 3600000);
