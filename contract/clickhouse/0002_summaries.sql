-- The summaries. Each one is written from the same batch as the records. Each has its amounts spread
-- over time by running totals, so minutes, 5 minutes and hours add up to the record exactly. A flow
-- counts once, in the first step that its record covers.
-- The collector is part of every key: each one numbers its own batches.
-- SummingMergeTree has no list of columns on purpose: with a list, a merge would keep any batch number
-- and not the highest one.

-- Every record but those with the mark extra (4): one row for the interface that it arrived on (direction 1) and one for
-- the interface that it left by (direction 2). Interface 0 is the router itself, or dropped traffic.
-- Never add up interfaces for a total of the enterprise.
CREATE TABLE IF NOT EXISTS interface_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    router UInt32,
    interface UInt32,
    direction UInt8,
    category UInt16,
    dscp UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (router, interface, time, direction, category, dscp, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour, for long periods.
CREATE TABLE IF NOT EXISTS interface_1h
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    router UInt32,
    interface UInt32,
    direction UInt8,
    category UInt16,
    dscp UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (router, interface, time, direction, category, dscp, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Counted records. A flow from S01 to S02 is one row, so both sites show it and a total counts it once.
CREATE TABLE IF NOT EXISTS site_pair_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_site UInt32,
    dst_site UInt32,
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
ORDER BY (toStartOfHour(time), src_site, dst_site, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS site_pair_1h
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_site UInt32,
    dst_site UInt32,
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
ORDER BY (toStartOfHour(time), src_site, dst_site, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Counted records, for filters by group, label and organization (P-07). The sites and the initiator are in
-- the key too, so one table answers any mix of site, region, label, organization, group and application.
CREATE TABLE IF NOT EXISTS range_pair_5m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_range UInt32,
    dst_range UInt32,
    src_site UInt32,
    dst_site UInt32,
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
ORDER BY (toStartOfHour(time), src_range, dst_range, src_site, dst_site, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS range_pair_1h
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_range UInt32,
    dst_range UInt32,
    src_site UInt32,
    dst_site UInt32,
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
ORDER BY (toStartOfHour(time), src_range, dst_range, src_site, dst_site, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Traffic with an end outside (scope internet), one row for each record: with a destination outside, the
-- direction is out and the site is the source's; else, with a source outside, it is in and the site is
-- the destination's. So the two never count one record twice.
-- mark 1 holds the counted records. mark 3 holds the records seen outside the firewall, with the site of
-- the router. The two are never added together.
CREATE TABLE IF NOT EXISTS outside_5m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    mark UInt8,
    site UInt32,
    direction UInt8,
    provider UInt32 COMMENT 'number of the provider list, or 1',
    asn UInt32,
    category UInt16,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (toStartOfHour(time), mark, site, direction, provider, asn, category, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS outside_1h
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    mark UInt8,
    site UInt32,
    direction UInt8,
    provider UInt32 COMMENT 'number of the provider list, or 1',
    asn UInt32,
    category UInt16,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (toStartOfHour(time), mark, site, direction, provider, asn, category, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Counted records, one row for each enterprise host and direction. Outside addresses are not here: there can
-- be millions of them, and the records answer for them. Contacted hosts are counted from the records too.
CREATE TABLE IF NOT EXISTS host_5m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    site UInt32,
    host IPv6,
    direction UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (site, host, direction, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
