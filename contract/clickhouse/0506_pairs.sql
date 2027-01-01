-- Who talked to whom by the hour, and the encrypted traffic of VPNs and partners. flo-worker writes these four tables, and flod never does: it
-- only drops their old partitions. 0505_servers.sql says how such a table is written, and how a question joins it with the records. The same
-- rules hold here, with the table counted in place of server_counted. contract/README.md says what the column why of removed_part means for them.

-- Counted records (mark 1), one row for each hour, client, server and application, without ports. The client is the host that began: the source
-- where initiator is 1, and the destination where it is 2. When nobody knows who began (3), known is 0 and the lower address is the client: the
-- lower one of the 16 bytes that flow stores. sent is what the client sent, and received what it got. So each record is in one of the two
-- amounts of one row, and the two together are the counted records exactly. Amounts are spread over time by internal/spread.
--
-- Two hosts that both began something have two rows in an hour. A question about "these two" adds them up.
--
-- range, scope, class and as are the facts of each end, as the record got them on arrival. Two pages and all filters need them to say the
-- same as from the records:
--   * the rankings by hosts that somebody met, and Top talkers: scope tells a host from an address of the firewall for NAT, which is none;
--   * New destinations: a destination is a provider list or a range (range), else an AS (as), else a prefix of the address;
--   * a selection by label, organization, group, provider, scope or class, and the name of a watched range beside a host (class).
-- They nearly always follow from the address, so they make no more rows and take little space.
--
-- sent_records and received_records are how many records have a part in the hour, in each direction. A small part of a long record can be 0 bytes
-- after the spreading, and the two hosts have met all the same. So "sent something" is sent_records > 0, and never sent > 0: that is how the
-- number of hosts comes out as from the records. A record that lasts over the end of an hour is in both hours here, so nobody adds up these
-- two over several hours to a number of flows.
CREATE TABLE IF NOT EXISTS host_pair_1h
(
    time DateTime('UTC') CODEC(Delta, LZ4),
    client IPv6,
    server IPv6,
    category UInt16,
    known UInt8 COMMENT '1: the client began. 0: nobody knows who did',
    client_site UInt32,
    server_site UInt32,
    client_range UInt32,
    server_range UInt32,
    client_scope UInt8,
    server_scope UInt8,
    client_class UInt8,
    server_class UInt8,
    client_as UInt32,
    server_as UInt32,
    collector UInt16,
    sent UInt64 CODEC(T64, ZSTD(1)),
    received UInt64 CODEC(T64, ZSTD(1)),
    sent_records UInt64 CODEC(T64, ZSTD(1)),
    received_records UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1,
    INDEX client_ix client TYPE bloom_filter(0.01) GRANULARITY 1,
    INDEX server_ix server TYPE bloom_filter(0.01) GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
PRIMARY KEY (time, client, server)
ORDER BY (time, client, server, category, known, client_site, server_site, client_range, server_range, client_scope, server_scope, client_class, server_class, client_as, server_as, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- Records seen outside the firewall (mark 3) that belong to a tunnel: internal/tunnels says which one, and each record belongs to one at most.
-- tunnel is the number of the single tunnel, and not that of its connection. direction is that of the enterprise: 1, in, is what the gateway
-- got from the other end. wrap is a number of internal/tunnels.Wrap. ip_version is that of the outside.
CREATE TABLE IF NOT EXISTS tunnel_5m
(
    time DateTime('UTC') CODEC(Delta, LZ4),
    tunnel UInt32,
    direction UInt8,
    wrap UInt8,
    ip_version UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMMDD(time)
ORDER BY (tunnel, time, direction, wrap, ip_version, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- The same by hour.
CREATE TABLE IF NOT EXISTS tunnel_1h
(
    time DateTime('UTC') CODEC(Delta, LZ4),
    tunnel UInt32,
    direction UInt8,
    wrap UInt8,
    ip_version UInt8,
    collector UInt16,
    bytes UInt64 CODEC(T64, ZSTD(1)),
    packets UInt64 CODEC(T64, ZSTD(1)),
    flows UInt64 CODEC(T64, ZSTD(1)),
    batch SimpleAggregateFunction(max, UInt64) CODEC(ZSTD(1)),
    INDEX batch_ix batch TYPE minmax GRANULARITY 1
)
ENGINE = SummingMergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (tunnel, time, direction, wrap, ip_version, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;

-- How far each collector is counted for the tables above, in the form of server_counted. Read it with FINAL. No row: nothing is counted yet.
-- pairs is host_pair_1h, and oldest is there the start of an hour. tunnels is tunnel_5m and tunnel_1h, and oldest is the start of 5 minutes.
-- From when on these three tables have everything stands in removed_part, as for each other summary: the largest until of that table. While Host
-- pairs are turned off, batch, taken, until and rule are 0 for them.
CREATE TABLE IF NOT EXISTS counted
(
    what LowCardinality(String) COMMENT 'pairs or tunnels',
    collector UInt16,
    batch UInt64 COMMENT 'each batch of flow up to this one is counted',
    taken UInt64 COMMENT 'the batches above batch, up to this one, are being counted now. The same as batch: none is',
    oldest DateTime('UTC') COMMENT 'the start of the oldest step that those batches touch. 1970: none is being counted',
    until DateTime('UTC') COMMENT 'what was stored before this moment is counted. It moves on without new flows, too. 1970: the stored days were never counted',
    rule UInt64 COMMENT 'for tunnels, Table.Mark (internal/tunnels) of the tunnels by which the stored days were counted last. For pairs 1. Another one than that of now, and 0: the stored days must be counted',
    version UInt64 COMMENT 'one more with each row of the collector. When the count is forgotten, because Host pairs were turned off, it goes on with the next multiple of 2^32'
)
ENGINE = ReplacingMergeTree(version)
ORDER BY (what, collector)
SETTINGS fsync_after_insert = 1, fsync_part_directory = 1;
