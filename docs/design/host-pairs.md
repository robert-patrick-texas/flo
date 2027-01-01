# Host pairs, by the hour

**flo keeps who talked to whom by the hour, longer than the flow records** (D-80). So a page that asks for hosts can look back 30 days and not only 10, and a ranking
by the hosts that somebody met does not read each record again. This is the first of the three ways out in [O-15](../DECISIONS.md#open).

## What it holds

**One row for each hour, client, server and application,** with what each of the two sent. It has no ports.

| Table | Key | Kept |
|---|---|---|
| `host_pair_1h` | hour, client, server, application, whether it is known who began, and what flo knows of both ends | `retention.pair_days`, 30 days |
| `counted` | what is counted (`pairs`, `tunnels`) and the collector: up to which batch, and up to when | one row for each |

- **The client is the host that began.** When nobody knows who began, the lower address stands first, and the row says so.
- **The two amounts of a row are the counted records exactly.** A record that lasts over the end of an hour is in both hours, in parts, by `internal/spread`.
- **"Met" is a record, and not a byte.** A small part of a long record can be 0 bytes, and the two hosts have met all the same.
- [`0506_pairs.sql`](../../contract/clickhouse/0506_pairs.sql) says what each column means.

## Who counts, and when

**`flo-worker` counts it in the same pass as the [servers](servers.md#who-counts-and-when)** and the tunnels of [VPNs and partners](vpn.md). It reads each new batch
of flow records once and gives it to all three. `flod` knows nothing of it, so this never costs a flow.

- **Each batch counts once.** The worker writes down which batches it takes before it stores them, and after a stop it takes the very same ones again. There is one
  counter with three sums (`internal/jobs/servercount`), and no copy of these rules.
- **The three do not wait for each other.** When one cannot be stored, such as for a lack of space, the others go on.
- **The job `count-pairs` counts the stored days,** the newest first: once after the update, and again after Host pairs were off. A correction of stored flows makes
  the pairs of its days again. A change of a server does not: a pair has no server.
- **What was never counted is never zero.** `removed_part` says from when on the table has everything ([why](../../contract/README.md#tables)). For the time before,
  the flow records answer, or a note says that nobody counted it.

## Room on the disk

| Limit | What goes |
|---|---|
| `retention.pair_days`, 30 as shipped | Days that are older |
| `retention.pair_percent`, 10 as shipped | The oldest day, while Host pairs take more than this part of the disk of the flow database. Never one of the newest 2 days |
| A limit of the disk (D-70) | Days of Host pairs without flow records go first, before any flow record |

- **`retention.pair_days = 0` turns Host pairs off** and removes every day of them. Each page then works from the flow records.
- **The first count ends at the first day for which the disk has no room.** A day needs as much free space as its flow records take, and 256 MB. Host pairs then
  begin with the day after it, and the older days are not counted later on. The result of the job says so.
- **At a limit of the disk, Host pairs cost some days of flow records.** A day that has flow records keeps its Host pairs, so the oldest flow records go. In one test
  with made-up traffic that was 2 days of 10. The share is a part of the whole disk, also when `retention.max_size` is the limit.
- **How small the table is depends on the network.** Made-up traffic has 1.6 to 2.2 flow records for each row, so there it takes about a fifth of their space. A real
  network can have far more. That is why it has a limit of its own.
- **It names people's computers.** So whoever runs flo decides how long it stays.

## Which page reads it

**A page reads it only when its answer is the same as from the flow records,** to the byte and to the host. A test asks each page both ways. The parts of an hour at
both ends of a period, and the newest batches, come from the flow records.

| Page | Reads Host pairs |
|---|---|
| Rankings by the hosts that somebody met | Always |
| The graph of hosts, the list Host pairs, two hosts by the hour, clients and destinations in Top talkers | For a period that begins before the oldest flow record, or is compared with one that does. Later it is no faster, and flo does not ask how far Host pairs are counted |
| New destinations | For the time before the period, by the same rule. So "new" means new in all days that Host pairs have. Flow records that are older than those are used up to 30 days before the period |
| Hosts that contact many others | For the usual values of the 7 days before, by the same rule. The period itself comes from the flow records, which are faster there |
| Internet and cloud | Never: it asks for no host |

- **What the table does not have goes to the flow records:** ports, services, DSCP, tags, routers, interfaces, packets, and the outside view.
- **Further back than the flow records the table is alone.** The answer says so, and says from when on ports are kept.

## What people see

- **Insight, Relationships, Hosts** has the list Host pairs below the graph: the other host, the application, sent, received, the hours in which they talked, and the
  first and last time. "Open Conversations" leads to the single connections, while they are kept.
- **For two hosts** a chart shows what they sent each other by the hour.
- **`flo pairs HOST [HOST]`** prints the same, and `POST /relations/pairs` gives it to a script.
- **A watched or threat range shows to operators and admins only** (D-26, D-32), as on the page of a host.
- **Collector health, `flo status` and Prometheus** say up to when Host pairs are counted, and how much they take.

## Known limits

- A list ends after 100,000 rows, and says so. Select less.
- Points shorter than an hour, and an hour of the day in a time zone that is half an hour off, come from the flow records.
- New destinations reads all days of the table. With 25 days there it took 1.7 times as long as from 11 days of flow records, in one test on a busy host.
- A page gains by Host pairs only where many flow records make one row. With 2 records for each row, the ranking by the hosts that somebody met took up to a fifth longer by the table, and
  with 13 a third less. That ranking reads the table always, because nobody knows yet how many records make a row in a real network.
- After `retention.pair_days` is raised, days that went by their age do not come back.
- **When `flo-worker` is away for longer than the flow records are kept,** what went in that time is in no Host pair. When it is back, Host pairs begin with the
  oldest whole day of flow records. Pages say so, and no longer show the older ones, although the table still has them.

## What stays out

- Ports in Host pairs, and a second table by the day.
- The other two ways out in O-15: numbers that are only about right, and panels that ask only when a person opens them.
