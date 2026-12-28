-- The summaries. Each one is written from the same batch as the records. Each has its amounts spread
-- over time by running totals, so minutes, 5 minutes and hours add up to the record exactly. A flow
-- counts once, in the first step that its record covers.
-- The collector is part of every key: each one numbers its own batches.
-- SummingMergeTree has no list of columns on purpose: with a list, a merge would keep any batch number
-- and not the highest one.
--
-- A rebuild fills a table beside this one, and the two change their names. Six rules, or it loses or doubles flows:
--   * it holds the delivery of flod (internal/control, Hold), and asks right before each swap whether its hold is still
--     in force. A batch that arrives between the copy and the swap would be gone;
--   * when the answer to that swap is lost, the table beside goes before the hold does: a swap that comes late then does nothing;
--   * it changes the names with EXCHANGE TABLES, and never replaces a partition: that is no single step, and after a kill the
--     old rows and the new ones both count;
--   * it keeps the highest batch number of each collector in each partition, or flod sends a stored batch again. Where nothing is left of a
--     collector, a row with amounts of 0 has it;
--   * a partition by month holds more than the rebuilt period: it copies all other rows as they are, also those whose
--     flow records are gone;
--   * it reads the flow records from one hour before the period on: amounts are spread past midnight.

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
-- the key too, so one table answers any mix of site, region, label, organization, group and application. So are scope
-- and class, as the flow got them on arrival: an interface can give a class too, and a range can change its own.
CREATE TABLE IF NOT EXISTS range_pair_5m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_range UInt32,
    dst_range UInt32,
    src_site UInt32,
    dst_site UInt32,
    src_scope UInt8,
    dst_scope UInt8,
    src_class UInt8,
    dst_class UInt8,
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
ORDER BY (toStartOfHour(time), src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS range_pair_1h
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    src_range UInt32,
    dst_range UInt32,
    src_site UInt32,
    dst_site UInt32,
    src_scope UInt8,
    dst_scope UInt8,
    src_class UInt8,
    dst_class UInt8,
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
ORDER BY (toStartOfHour(time), src_range, dst_range, src_site, dst_site, src_scope, dst_scope, src_class, dst_class, category, initiator, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Traffic with an end outside (scope internet), one row for each record: with a destination outside, the
-- direction is out and the site is the source's; else, with a source outside, it is in and the site is
-- the destination's. So the two never count one record twice.
-- mark 1 holds the counted records. mark 3 holds every record seen outside the firewall, with the site of
-- its enterprise end: the source's, or the destination's when only the source is outside. One with neither end outside, such as management traffic or a gap in the NAT, is there too, as out: so
-- the total is that of the records. The two marks are never added together.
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

-- Counted records, one row for each enterprise host and direction: a flow between two of them has two rows. far_site is
-- the site of the other end. With it the query layer keeps only the row of the near end, by the rank or the selection in
-- contract/query.md. Outside addresses are not here: there can be millions of them, and the records answer for them.
-- Contacted hosts are counted from the records too.
CREATE TABLE IF NOT EXISTS host_5m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    site UInt32,
    far_site UInt32,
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
ORDER BY (site, host, direction, far_site, time, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
