-- What flod and flo-worker measure. A row that is written twice replaces itself: read these tables with FINAL. So flod
-- can say later that a router was silent, and send a minute again after an error. What flod measures goes through the
-- spool like the flows.

-- model.RouterMinute: one row for each accepted router, domain and minute, also for a silent one. not_stored, not_set and
-- extra are parts of records. NetFlow v9 counts packets: lost_packets is what is missing for certain, and lost_records is worked out from
-- it. The pages show the records. The load test (tests/load) holds one against the other. A rebuild of kind role writes not_set and unmetered again.
-- broken also holds records without the input interface or the bytes: they are stored, and are not in records. copies also holds packets with
-- records that another exporter of the router had sent.
CREATE TABLE IF NOT EXISTS router_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    router UInt32,
    domain UInt32,
    collector UInt16,
    site UInt32,
    reporting Bool,
    packets UInt64,
    records UInt64,
    lost_packets UInt64,
    lost_records UInt64,
    copies UInt64,
    late UInt64,
    no_template UInt64,
    bad_time UInt64,
    broken UInt64,
    not_stored UInt64,
    not_set UInt64,
    extra UInt64,
    unmetered Bool,
    peak_10s UInt32,
    clock_ms Int64,
    sampling UInt32
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (router, time, domain, collector);

-- model.CoverageMinute: how complete the counted traffic of a site is. No row for any site: flod did not run. flod
-- writes it, and flo-worker writes it again from router_1m when it rebuilds after a change of a role: else a site whose
-- role was set late would have totals and no coverage.
CREATE TABLE IF NOT EXISTS coverage_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    site UInt32,
    direction UInt8,
    collector UInt16,
    expected UInt16,
    reporting UInt16,
    share Float32
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (site, direction, time, collector);

-- model.CollectorMinute.
CREATE TABLE IF NOT EXISTS collector_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    collector UInt16,
    name LowCardinality(String),
    version LowCardinality(String),
    settings UInt32,
    packets UInt64,
    records UInt64,
    peak_10s UInt32,
    kernel_drops UInt64,
    unknown UInt64,
    broken UInt64,
    not_stored UInt64,
    spool_bytes UInt64,
    spool_limit UInt64,
    spool_records UInt64,
    oldest_ms UInt64,
    write_ms UInt32,
    searchable_ms UInt32,
    cpu_percent Float32,
    memory_used UInt64,
    memory_all UInt64,
    disk_used UInt64,
    disk_all UInt64,
    buffer_asked UInt64,
    buffer_got UInt64
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (collector, time);

-- model.Sender: the waiting list. PostgreSQL knows which addresses an admin ignores.
CREATE TABLE IF NOT EXISTS sender_1m
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    address IPv6,
    domain UInt32,
    collector UInt16,
    format LowCardinality(String),
    packets UInt64
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (address, domain, time, collector);

-- model.RouterState as JSON: the newest one for each router and domain.
CREATE TABLE IF NOT EXISTS router_state
(
    router UInt32,
    domain UInt32,
    collector UInt16,
    time DateTime('UTC'),
    state String CODEC(ZSTD(1))
)
ENGINE = ReplacingMergeTree(time)
ORDER BY (router, domain, collector);

-- model.RouterEvent.
CREATE TABLE IF NOT EXISTS router_event
(
    time DateTime('UTC'),
    router UInt32,
    domain UInt32,
    kind LowCardinality(String),
    collector UInt16,
    detail String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (router, time, domain, kind, collector);

-- model.RouterInterface: the interface table that a router sends with its flows.
CREATE TABLE IF NOT EXISTS router_interface
(
    router UInt32,
    interface UInt32,
    time DateTime('UTC'),
    name String,
    description String
)
ENGINE = ReplacingMergeTree(time)
ORDER BY (router, interface, name);

-- model.InterfaceCounters, from vakr or SNMP. flo-worker writes it. NULL is not known.
CREATE TABLE IF NOT EXISTS interface_counter
(
    time DateTime('UTC') CODEC(DoubleDelta, ZSTD(1)),
    router UInt32,
    interface UInt32,
    seconds UInt32,
    in_bytes Nullable(UInt64),
    out_bytes Nullable(UInt64),
    in_errors Nullable(UInt64),
    out_errors Nullable(UInt64),
    in_drops Nullable(UInt64),
    out_drops Nullable(UInt64),
    source LowCardinality(String)
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (router, interface, time);
