-- The traffic of the enterprise servers (docs/DECISIONS.md, D-72). flo-worker writes these three tables, and flod never does: it does not
-- know that there are servers. So flod does not ask them which batches they hold. It only drops their old partitions, as those of the others.
--
-- Counted records (mark 1), one row for each end that belongs to a server: a flow between two servers has two rows, and so has one between two
-- addresses of the same server. internal/servers says which server that is, by the start of the record (from_ms of flow). site is the site of
-- that end. far_server and far_site are the server (0: none) and the site of the other end. direction is that of the server: 2, out, is what it
-- sent, so the server is the source. initiator is as in flow: 1 the source, 2 the destination, 3 not known. Amounts are spread over time by
-- internal/spread, as in every summary.
--
-- Both rows of a flow say the same, so a question keeps one of them, and never adds up the two:
--   * of all flows with a server:       direction = 2 OR far_server = 0
--   * of the flows of some servers S:   server IN S AND (direction = 2 OR far_server NOT IN S)
--   * with a row for each server:       direction = 2 OR far_server != server
-- Without far_server nobody could tell: a server with two addresses that talk to each other would have that traffic twice.
--
-- Two ways of writing, never both at once:
--   * each minute the batches of flow that are new, by the numbers in server_counted below;
--   * a day again, when a server changed or a correction changed the records: beside the table, with the batches up to server_counted
--     alone, and then in its place in one step: server_5m after each day, and server_1h once, after the last day of the job or of the correction.
--     0002_summaries.sql has the rules for that. The hold of flod is not needed.
CREATE TABLE IF NOT EXISTS server_5m
(
    time DateTime('UTC') CODEC(Delta, LZ4),
    server UInt32,
    direction UInt8,
    site UInt32,
    far_server UInt32,
    far_site UInt32,
    category UInt16,
    initiator UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (server, time, direction, site, far_server, far_site, category, initiator, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS server_1h
(
    time DateTime('UTC') CODEC(Delta, LZ4),
    server UInt32,
    direction UInt8,
    site UInt32,
    far_server UInt32,
    far_site UInt32,
    category UInt16,
    initiator UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (server, time, direction, site, far_server, far_site, category, initiator, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- How far each collector is counted. Read it with FINAL. No row: nothing of that collector is counted yet.
--
-- flo-worker writes a row before it puts new batches into the two tables, with taken, and one after that, with batch = taken. In between, and
-- after a stop, the tables can hold a part of the batches from batch to taken. All of that part is at oldest or later. So a question that joins a
-- table and the records takes
--   * from the table: the steps that end at oldest or before. All steps, when batch = taken;
--   * from the records: every batch in the time after those steps, and before that only the batches above taken.
-- It reads the row again when it is done. Another taken means that new batches came in while it read: then it asks once more.
CREATE TABLE IF NOT EXISTS server_counted
(
    collector UInt16,
    batch UInt64 COMMENT 'each batch of flow up to this one is counted, in both tables',
    taken UInt64 COMMENT 'the batches above batch, up to this one, are being counted now. The same as batch: none is',
    oldest DateTime('UTC') COMMENT 'the start of the oldest 5 minutes that those batches touch. 1970: none is being counted',
    until DateTime('UTC') COMMENT 'what was stored before this moment is counted: servers_counted in the API. It moves on without new flows, too. 1970: the stored days of this collector were never counted, so nobody may say up to when',
    servers UInt64 COMMENT 'Table.Mark (internal/servers) of the servers by which the stored days were counted last. Another one than that of now: they must be counted again. 0: they must be counted too, because they never were, or because some traffic was counted by other servers',
    version UInt64 COMMENT 'one more with each row of the collector'
)
ENGINE = ReplacingMergeTree(version)
ORDER BY collector
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
