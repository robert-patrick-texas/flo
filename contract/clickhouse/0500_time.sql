-- Every question reads the time of every row in its period. DoubleDelta made that the slowest column of all to read: slower than an address, which
-- has four times the bytes. Delta with LZ4 takes a third of the time. It takes a quarter of a byte more for a flow record, and in the summaries
-- about the same space. Only new and joined parts get it: this changes no stored row, so it takes no time on a large table, and an old day is
-- read as before until it expires.
ALTER TABLE flow MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE interface_1m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE interface_1h MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE site_pair_1m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE site_pair_1h MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE range_pair_5m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE range_pair_1h MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE outside_5m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE outside_1h MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE host_5m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE router_1m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE coverage_1m MODIFY COLUMN time CODEC(Delta, LZ4);
ALTER TABLE collector_1m MODIFY COLUMN time CODEC(Delta, LZ4);
