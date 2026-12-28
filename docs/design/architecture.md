# Architecture and sizing

## Recommended architecture

flo has five components: a flow collector, a CLI with a TUI, a web API, a web interface and a background worker. Their detailed design, including custom dashboards, is in Components and dashboards.

| Part | Choice | Notes |
| --- | --- | --- |
| Collector | Go with [GoFlow2](https://github.com/netsampler/goflow2) decoding (BSD license) | Decodes, enriches and sets `counted` in one process |
| Buffer | Append-only spool on each collector’s disk | Size it for the longest database outage you will tolerate |
| Flow store | ClickHouse, one table of records plus narrow summaries ([data model](data-model.md)) | A batch is sent again safely because the collector asks first. ClickHouse's own [deduplication](https://clickhouse.com/docs/concepts/features/operations/insert/deduplicating-inserts-on-retries) lost batches in a trial ([data model](data-model.md#written-once)) |
| Metadata | PostgreSQL | Sites, prefixes, interface roles, users, saved views, audit |
| API | Go, one query layer for web, CLI and TUI | Operators never write SQL |
| Web | TypeScript, SvelteKit, charts drawn by flo (D-46) | The map is drawn by flo from site coordinates. No map service |
| Service control | systemd | No Kubernetes |

Python fits test data and offline analysis. Rust has no clear job here until profiling finds one.

**Ubuntu VM check:** recent ClickHouse releases (26.6 and later) [need AVX2](https://github.com/akvorado/akvorado/blob/main/console/data/docs/10-install.md), which some hypervisors hide from guests. Confirm it before provisioning.

### Views

| View | Built from | Watch for |
| --- | --- | --- |
| Top talkers, top applications | Counted records | Compute “Other” from the true total |
| Hosts contacting many hosts | Counted records | Unique counts cannot be added across time: flo counts them from the flow records ([data model](data-model.md#summaries)) |
| Interface utilization | SNMP counters from vakr, with flow data as the breakdown | Show the unexplained difference as its own band |
| Application volume | Counted records | Show the unclassified share |
| Heatmaps | Site-pair summary | A 100 × 100 site matrix is only 10,000 cells |
| Waffle charts | Any share of a total | Not a built-in ECharts type; a small custom component |
| Host-to-host Sankey | Counted records | Separate source and destination columns to avoid loops |
| Site to application to subnet or ASN Sankey | Site and application summary with ASN lookup | Limit to 10 to 25 nodes per column |


## Sizing

Plan for 40,000 to 250,000 records per second at peak until you have measured it [ESTIMATE]. That is a large enterprise’s users × 0.2 to 1 new connection per second × 2 directions × 4 to 5 routers that see each flow. The connection rate is an assumption and drives most of the range.

Two test tables of made-up flows, 29 columns wide, compressed to 24 and 26 bytes per row in ClickHouse 26.12. Real traffic is less regular, so use 24 to 80 bytes as the range.

| Average records/s over 24 hours | 10 days | 15 days | 30 days |
| --- | --- | --- | --- |
| 10,000 | 0.2 to 0.7 TB | 0.3 to 1.0 TB | 0.6 to 2.1 TB |
| 25,000 | 0.5 to 1.7 TB | 0.8 to 2.6 TB | 1.6 to 5.2 TB |
| 50,000 | 1.0 to 3.5 TB | 1.6 to 5.2 TB | 3.1 to 10.4 TB |
| 100,000 | 2.1 to 6.9 TB | 3.1 to 10.4 TB | 6.2 to 20.7 TB |

Summaries, merge space and replicas are extra. Load is concentrated in business hours, so the 24-hour average will sit well below the peak.

**Start with one VM.** Capacity is unlikely to force a split within the planned range. Outages are the better reason to use a second host.

### Measured at full size

On one server with 64 cores and 377 GB of memory, with made-up flows (`make load`, December 28, 2026):

| Load | Result |
| --- | --- |
| 100,000 records a second for an hour | 363 million records, none lost, each total exact. `flod` used 0.6 cores and ClickHouse 0.7. 95 of 100 flows could be searched within 3 seconds |
| 250,000 a second for 15 minutes | None lost, each total exact. In the busiest minute `flod` used 1.3 cores and ClickHouse 2.4, and the spool held 30 MB at most |
| 100,000 a second, while two people search 10 days with a billion records again and again | None lost. ClickHouse used up to 32 cores. The largest services took 1.5 seconds, and all conversations on one port 5.6 |
| Pages for 25 people, 100 million records | 95 of 100 pages in 1.7 seconds |
| Pages for 25 people, a billion records | 95 of 100 pages in 7 seconds, half of them in 2: too slow ([O-15](../DECISIONS.md)) |

A record took 31 bytes with all its summaries. So collecting needs few cores, and people who search need many.

### How far one VM goes

| Peak records per second | One VM [ESTIMATE] | Confidence |
| --- | --- | --- |
| Up to 50,000 | 16 vCPU, 64 GB | High |
| 100,000 | 24 vCPU, 128 GB | High. Akvorado, a similar design, is [reported](https://vincent.bernat.ch/en/blog/2022-akvorado-flow-collector) to handle this on 24 vCPU and 64 GB |
| 250,000 | 32 to 48 vCPU, 256 GB | Medium. Prove it with generated traffic first |
| Above 300,000 | Give ClickHouse its own host | Low. Nothing found or tested covers this |

Size the disk from the table above, on local NVMe.

- **Receiving and storing need few cores.** In a small test on December 26, 2026, one 2.1 GHz core decoded about 900,000 records per second. ClickHouse wrote 300,000 to 500,000 per second for each core used, with three summaries. The data was made up, and the test was too short to include most background merging. Real cost will be several times higher, which still leaves most of the VM free.
- **Long searches are the real limit.** The same test read about 55 million rows per second per core from memory. At an average of 25,000 records per second, a search across all sites takes about 2 seconds for one day and 16 seconds for 10 days on 24 cores. At an average of 100,000, 10 days takes over a minute. Several people searching at once share those cores. Reading from disk is slower.
- **Summaries must group well.** With unrelated sites, routers and applications in one summary, it was almost as large as the detail, and writing took 4 to 5 times the processor time. Keep separate, narrow summaries for sites, applications and interfaces.

### Rules for sharing one host

- **Protect the collector.** Give it processor priority, and cap ClickHouse at about 60% of memory. A heavy search must never cause lost flows.
- **Use three virtual disks:** collector spool, ClickHouse, and PostgreSQL with the system.
- **Keep the VM inside one processor socket** of the physical host. Memory on the other socket is slower.
- **Avoid snapshots and live migration in busy hours.** Even a short pause can lose flows, because routers do not resend them.

### When to use a second host

| Order | Move | When |
| --- | --- | --- |
| 1 | A backup VM of the same size on another physical host, with its own collector and full database (pattern B in [resilience](resilience.md)) | Before operators depend on flo |
| 2 | A small third VM that only votes, or a full third node (pattern C) | Manual promotion proves too slow, or a node is wanted in each of three data centers |
| 3 | ClickHouse off the shared VM | Its load stays above 50% at peak, or searches stay slow after tuning |
| 4 | Split the data across several ClickHouse servers | One server cannot hold or search it. Avoid this as long as possible, because ClickHouse does not rebalance by itself |

With one VM, every restart of the VM loses the flows sent during it. A restart of the collector alone loses none while it is short enough for the [receive buffer](operations.md#where-flo-must-differ). A backup VM fixes the first. The routers send to one shared address, and BGP moves it to the backup when the primary stops.

The collector should report the signs that it is time to move: dropped packets, a spool still growing after 5 minutes, slow searches and disk above 70%.

### Local retention and later archive

- **Make retention one setting.** Partition detail by day and offer 10, 15 or 30 days. If the disk passes a set limit, drop the oldest day early. `flo status`, `flo check health` and the header of the pages say so as a fault. No alert rule does.
- **Keep summaries longer than detail.** The [data model](data-model.md#summaries) lists them with their periods. They are small enough to keep locally for a year or more, which preserves trends after detail expires. Interface summaries must include every record a router sent, not only counted ones, so that a pair of routers can be combined quickly. Routers in a row need the stored records, so that view reaches back only as far as detail is kept.
- **Reserve the archive hook now, build it later.** Because days are separate partitions, a later job can write each closed day to Parquet files or send it to a SIEM without changing the collector.
- **Watch SIEM volume.** At an assumed 400 bytes per JSON event, 10,000 records per second is about 350 GB a day, and 50,000 is about 1.7 TB. If the SIEM is licensed by volume, send counted records or summaries to it and keep full detail in files.
