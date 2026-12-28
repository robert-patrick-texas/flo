-- The measured clock is the smallest delay now, so it leaves out the part of a second that the header of a packet does not have. sent_ms
-- repeats model.Record.Sent.
ALTER TABLE flow MODIFY COLUMN sent_ms Int64 ALIAS least(toUnixTimestamp64Milli(exported) + 999 + clock, toUnixTimestamp64Milli(received));
