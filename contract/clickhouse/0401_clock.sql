-- How far the clock of the router was behind, in ms, as flo measured it. clock_shift is 0 up to a minute, and an interface index can
-- change its meaning within that minute. sent_ms repeats model.Record.Sent.
ALTER TABLE flow ADD COLUMN IF NOT EXISTS clock Int64 DEFAULT clock_shift CODEC(ZSTD(1)) AFTER clock_shift;
ALTER TABLE flow ADD COLUMN IF NOT EXISTS sent_ms Int64 ALIAS least(toUnixTimestamp64Milli(exported) + clock, toUnixTimestamp64Milli(received)) AFTER from_ms;
