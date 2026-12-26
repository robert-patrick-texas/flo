-- Flow records and their summaries. docs/design/data-model.md has the rules.
--
-- Who writes: flod only (package chstore), and flo-worker when it rebuilds a period: 0002_summaries.sql has the
-- rules for that.
-- Written once: no table has a deduplication window. A server that is killed at the wrong moment can
-- lose a batch and then call it a double. So:
--   * the collector gives each batch a number that only grows, and sends the batches in order. A new number is above
--     the highest one in the spool and in every table here for this collector. A spool that begins new, on a new disk
--     or a new server, asks the tables. When they do not answer, it begins at the time in ms, which is higher than any
--     number given before. Else the next line would call new batches stored, and drop them;
--   * one insert holds one table and one partition: it makes one part, stored whole or not at all;
--   * after any error or start it asks each table and partition "is there a row of this collector with
--     batch >= N?" and sends only what is missing. In a summary, write toUInt64(max(batch)): the column has another type;
--   * every insert runs with async_insert = 0. An insert without rows is left out.
-- Nothing expires by itself. chstore drops old partitions, by the options retention.*, and the
-- oldest day first when the disk is too full. A monthly partition goes when its last day is too old.
-- Fixed numbers for sites, ranges and categories are in internal/model/numbers.go.

CREATE TABLE IF NOT EXISTS flow
(
    -- Where the record counts in time: model.Record.Span, in seconds.
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),

    router UInt32 CODEC(ZSTD(1)),
    domain UInt32 CODEC(ZSTD(1)),
    collector UInt16 CODEC(ZSTD(1)),
    batch UInt64 CODEC(ZSTD(1)),

    -- As the router sent them. clock_shift is what to add, in ms.
    start DateTime64(3, 'UTC') CODEC(Delta, ZSTD(1)),
    end DateTime64(3, 'UTC') CODEC(Delta, ZSTD(1)),
    exported DateTime64(3, 'UTC') CODEC(Delta, ZSTD(1)),
    received DateTime64(3, 'UTC') CODEC(Delta, ZSTD(1)),
    stored DateTime('UTC') CODEC(Delta, ZSTD(1)),
    clock_shift Int64 CODEC(ZSTD(1)),

    -- IPv4 is stored as ::ffff:a.b.c.d. ip_version says what it was.
    src_addr IPv6 CODEC(ZSTD(1)),
    dst_addr IPv6 CODEC(ZSTD(1)),
    src_port UInt16 CODEC(ZSTD(1)),
    dst_port UInt16 CODEC(ZSTD(1)),
    src_range UInt32 CODEC(ZSTD(1)),
    dst_range UInt32 CODEC(ZSTD(1)),
    src_site UInt32 CODEC(ZSTD(1)),
    dst_site UInt32 CODEC(ZSTD(1)),
    src_scope UInt8 CODEC(ZSTD(1)),
    dst_scope UInt8 CODEC(ZSTD(1)),
    src_class UInt8 CODEC(ZSTD(1)),
    dst_class UInt8 CODEC(ZSTD(1)),
    src_as UInt32 CODEC(ZSTD(1)),
    dst_as UInt32 CODEC(ZSTD(1)),

    ip_version UInt8 CODEC(ZSTD(1)),
    protocol UInt8 CODEC(ZSTD(1)),
    tcp_flags UInt16 CODEC(ZSTD(1)),
    dscp UInt8 CODEC(ZSTD(1)),
    vrf UInt32 CODEC(ZSTD(1)),
    next_hop IPv6 CODEC(ZSTD(1)), -- ::  the router sent none
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    in_if UInt32 CODEC(ZSTD(1)),
    out_if UInt32 CODEC(ZSTD(1)),
    in_role UInt8 CODEC(ZSTD(1)),

    category UInt16 CODEC(ZSTD(1)),
    rule UInt32 CODEC(ZSTD(1)),
    router_app LowCardinality(String) CODEC(ZSTD(1)), -- the application that the router named
    initiator UInt8 CODEC(ZSTD(1)),
    tags Array(UInt32) CODEC(ZSTD(1)),
    mark UInt8 CODEC(ZSTD(1)), -- model.Mark: 1 counted, 2 kept, 3 outside, 4 extra (in no summary)
    settings UInt32 CODEC(ZSTD(1)),

    -- model.Record.Span in ms, for spreading a record over time in a query. Multiply in 128 bits, toUInt128(bytes) *
    -- ms, and in Go with bits.Mul64: 64 bits overflow without an error. A total from these records takes only the part of
    -- a record inside the period, so it reads from one hour before the period on.
    to_ms Int64 ALIAS greatest(toUnixTimestamp64Milli(start), toUnixTimestamp64Milli(end)) + clock_shift,
    from_ms Int64 ALIAS greatest(toUnixTimestamp64Milli(start) + clock_shift, greatest(toUnixTimestamp64Milli(start), toUnixTimestamp64Milli(end)) + clock_shift - 3600000),

    INDEX batch_ix batch TYPE minmax GRANULARITY 1,
    INDEX src_ix src_addr TYPE bloom_filter(0.01) GRANULARITY 1,
    INDEX dst_ix dst_addr TYPE bloom_filter(0.01) GRANULARITY 1
)
ENGINE = MergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (toStartOfFiveMinutes(time), mark, src_site, dst_site, src_addr, dst_addr)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
