# Data model

What flo stores, and when each fact is added. The tables are in
[`contract/clickhouse`](https://github.com/robert-patrick-texas/flo/tree/main/contract/clickhouse)
and [`contract/postgres`](https://github.com/robert-patrick-texas/flo/tree/main/contract/postgres),
and the Go types in `internal/model`. They follow this page; where one differs, that is a
fault. A trial on December 26, 2026 settled the sort order, the summaries and the way to
write each batch once, with one billion made-up records in ClickHouse 26.8.

## Rules

- **One stored record for each record that a router sent.** Raw fields never change.
- **A record is counted or it is not.** The mark is set on arrival, from the role of the
  input interface. ([counting](counting.md))
- **Numbers, not names, in flow records.** Sites, routers, interfaces, ranges and
  categories have a number that is never used again. Names can change; numbers don't.
- **Everything a person can create has a fixed ID.** The prototype uses names as keys. The
  product must not.
- **Times are stored in UTC.**
- **Unknown is a value of its own.** It is never 0 and never blank. Numbers of sites, ranges
  and categories start at 100. The fixed ones below that have a meaning: a site can be
  *outside* (1), *not known* (2) or *none* (3, for multicast and link-local). "Outside" and
  "not known" are different facts. A 0 in a flow record means that a program forgot the field.
  Only an AS number, a VRF and an interface index may be 0.

## What is added when

| Fact | Added | So an edit changes |
|---|---|---|
| Site, scope, class, range number | On arrival | New flows |
| Interface role and the counted mark | On arrival | New flows. The worker can rebuild a chosen period |
| Category, and why | On arrival | New flows |
| Who started the conversation | On arrival | New flows |
| Tags | On arrival | New flows. An admin can correct a chosen period from the command line |
| Region, organization, label, group | When a query runs | Past and new flows |

## Range numbers

Each address of a flow gets one number on arrival. It names the smallest known range that
holds the address:

1. an enterprise, partner, watched or threat range from any source, labels included. Every
   prefix that a label, a group, a rule or a watch list names is such a range
2. else the provider whose published list holds it, such as Microsoft 365: one number for
   each list, not for each range in it
3. else *unassigned* (2) for private address space that no range covers, *none* (3) for
   multicast, broadcast and link-local, and *other Internet* (1) for the rest

The published settings hold the merged table: one row for each prefix, with every fact
complete. So the smallest range says everything, and nobody looks at the larger ones.

A table in memory leads from the number to the region, organization, labels and groups of
that range. So these can change at any time without touching a stored flow.

**A range that is gone keeps its row there,** marked as ended, as long as the longest summary is
kept. Stored flows still carry its number. Its facts are those of the range that holds the prefix
now. A prefix that comes back gets a new number.

**A new, smaller range is the exception.** Flows stored before it carry the number of the
larger range, or of one around that: look on until one is older than the flow. Until the worker has rebuilt the summary, a filter on the new range reads the
detail records, and the page says so.

## Flow records (ClickHouse)

One table, `flow`, one partition for each day, kept 10, 15 or 30 days.

| Group | Columns |
|---|---|
| Origin | router, observation domain, collector, batch |
| Time | start, end, exported, received, stored; how far the router's clock was behind; the clock shift, if one was used; and `time`, where the record counts: the start, corrected by the shift |
| Ends, for source and for destination | address, port, range number, site, scope, class, AS number |
| Network | IP version, protocol, TCP flags, DSCP, VRF, next hop |
| Amount | bytes, packets |
| Interfaces | input, output, role of the input interface |
| Meaning | category, the rule that chose it, the application that the router named, who started it, tags |
| Counting | the mark: counted, kept, outside or extra; and whether the router metered the record as it left |
| Versions | version of the settings used |

**Sort order:** 5 minutes, mark, source site, destination site, source address, destination
address. It took 27 bytes a record in the trial, against 35 when sorted by router, and most
questions were faster. Each of the two addresses has a bloom filter index: a rare address
over 10 days takes about 0.1 seconds, and 1.3 to 1.7 without the index.

**Form on the disk.** Nearly every question reads the times, the addresses, the ports, the sites,
the router and the amounts. These columns are packed with LZ4, and the others with ZSTD. LZ4
takes about 5 bytes more a record in generated flows, and such a question takes about 15 percent
less processor time.

**A class is a set.** A partner can also be watched, so the class is one bit for each. A chart
with one class for each address uses the first in the order threat, watched, extranet,
internal, internet.

**A router's clock can be wrong.** When it differs from the collector's by more than 5
seconds, flo stores the difference as the clock shift, uses it in every summary and page, and
reports the router. The start and end stay as the router sent them. A record whose corrected
end is still over a day before its arrival, or in the future, has a time of no use: the shift
then puts its end at its arrival, and the router is reported. Tests give the
collector a clock of their own, so that a made-up day can be sent in minutes.

**The measure of a clock is the smallest delay of the last 5 minutes.** An export packet has only the full
second in which it was sent, and it can be late. Both add to the delay, and neither takes from it. So one late
packet moves no record. When the middle one of the last 5 packets is more than 2 seconds away, the router has
another clock, and the measure begins again. Below 5 seconds flo corrects nothing: up to so much traffic can
stand in the minute beside its own.

## Summaries

Narrow summaries, written with the same batch as the records:

| Summary | Steps | One row for each | Holds |
|---|---|---|---|
| `interface` | 1 minute, 1 hour | router, interface, direction, category, DSCP | Every record, counted or not, but *extra* ones ([counting](counting.md#cases-that-break-the-simple-rule)) |
| `site_pair` | 1 minute, 1 hour | source site, destination site, category, who started it | Counted records |
| `range_pair` | 5 minutes, 1 hour | source range, destination range, the two sites, scopes and classes, category, who started it | Counted records |
| `outside` | 5 minutes, 1 hour | mark, site, direction, provider list, AS number, category | Counted records with an end outside, and beside them every record seen outside the firewall |
| `host_5m` | 5 minutes | site, site of the other end, enterprise host, direction | Counted records |

One more has the traffic of the [enterprise servers](servers.md): `server_5m`, with steps of 5 minutes and an hour. It has one row for each server, direction, its site,
the other server and site, category, and who started it. `flo-worker` writes it from the stored records, a minute or two later, and `flod` knows nothing of it.

The same pass over the records fills two more:

- **[Host pairs](host-pairs.md),** `host_pair_1h`: one row for each hour, client, server and application, without ports.
- **The outside of [VPNs and partners](vpn.md),** `tunnel_5m` and `tunnel_1h`: one row for each tunnel, direction, way of wrapping, and IP version.

Each holds bytes, packets and flows, the collector, and the highest batch number in the row.
Each has its own table for each step, such as `site_pair_1h`, written from the same batch.

| Kept, unless an option says otherwise | Days |
|---|---|
| Flow records | 10 |
| Steps of 1 and 5 minutes | 30 |
| Steps of an hour | 400, and 90 for `range_pair` |
| Host pairs | 30, and 10 percent of the disk at most |

**Old data goes only while flows come in.** By a clock that is far ahead, all data would be too old. So
flo removes nothing by its age unless the table `flow` has records of both days before today, or had them
until they went early. When the routers stop sending for good, the last records stay, past the
limit that the options set, and `flo spool status` says so. An admin can remove them:
[`flo flows remove`](../guide/admin.md#remove-flow-records). The settings database has the same guard: its daily
clean-up removes nothing unless it also ran the day before.

### What goes before its time

Three options limit the space, and the strictest one counts (D-70): `retention.disk_percent` and `retention.disk_free` are about
all that is on the disk, and `retention.max_size` is about the flow records and the summaries alone. `flod` looks each minute.
While a limit is exceeded, one part goes each ten minutes, in this order:

1. The oldest day of Host pairs that has no flow records any more.
2. The oldest day of flow records.
3. When only the newest day is left: the oldest part of the largest summary. That is a day of a summary by minutes, and a month of
   one by the hour.

| Never goes early | Why |
|---|---|
| The newest day of flow records | It answers what happens now |
| 7 days of the summaries by minutes, this month and the last one of those by the hour | Each page compares with the week or the month before |
| Coverage, counters, the state of routers | They are small, and without coverage nobody knows how complete a total is |

- **When all that may go takes less than a tenth of the used space, nothing goes.** Then other files fill the disk, and all
  history would go for nothing. `flo spool status` says so.
- **The demo network goes first.** It stays 2 percent below each limit.
- **A summary goes only while the flow records confirm the clock,** as for its age.
- **Each part is written down before it goes,** in the table `removed_part`: which one, up to when, and why.
  So a stop in the middle does no harm. What comes late for such a part goes at the next clean-up, and a correction
  of stored flows does not fill it again. Pages read each table only from the end of its last removed part on. They say what is
  not kept, and never show it as zero.

**Why hours have tables of their own.** With 25 questions at once over 10 days, 95 of 100 took
under 14.2 seconds from the minutes, and under 4.4 from the hours.

**Why the sites are in a range pair.** One table then answers any mix of site, label, organization,
group and application. A range leads to one site, so they add almost no rows. In 100 million
made-up records of one day, the sites, who started it and the collector added no more than 400
rows to 26 million, and 6.5% to the size. There, the client always started the conversation;
real traffic can add more.

**Scope and class are in it too,** because both are written on arrival. An interface can give a
class that its range does not have, and a range can change its own. Taken from the range as it is
today, the same question would then have two answers. Measured with made-up flows, they add 0.6%
to the rows at full load, and 0.1% at the load of a pilot.

**Why the other site is in `host_5m`.** A flow between two enterprise hosts has two rows. The
other site says which of the two is the near end, so that a ranking counts the flow once
([rule](../../contract/query.md#which-table)). It costs much, measured with made-up flows: 39 million
rows and 315 MB against 18 million and 110 MB at the load of a pilot, and 38 million rows and 304 MB
against 1.5 million and 12 MB at full load. Made-up flows choose their sites more freely than people do. [SPECULATION] So real traffic adds fewer rows. Measure it in the
pilot. If it is large there too, keep this table for a shorter time than `retention.minute_days`.

**Hosts contacted are counted from the records.** A sketch in `host_5m` was 80 to 98% of its
size. Outside addresses are not in it: there can be millions.

**A record is in `outside` once.** With its destination outside, it is outbound of its source's
site. Else, with its source outside, it is inbound of its destination's site. A record from outside
the firewall with neither end outside is there too, as outbound, so that the total stays true.

**Why a site pair.** A flow from Site 01 to Site 02 belongs to both. One row for the pair
lets either site show it, and a total over both still counts it once.

**Why a range pair.** Groups, labels and organizations are made of ranges. Without this
summary, the Enterprise and Internet buttons would read every stored record.

### Bytes are spread over time

A record covers a period, often 60 seconds. Its bytes and packets go to the minutes
between its start and its end, in proportion. Without this, a steady transfer looks like a
row of spikes.

- **The parts add up to the record exactly.** Each part is the difference of two running
  totals: the share up to the end of the step, rounded down, minus the share up to its
  start. So minutes, 5 minutes and hours also agree with each other. A rule such as "the last
  minute takes the remainder" does not do that.
- **A flow counts once,** in the first step that it covers.
- **Multiply in 128 bits:** `bits.Mul64` in Go, `toUInt128` in ClickHouse. A large record times its
  length in ms does not fit in 64, and ClickHouse gives a wrong number without an error.
- **A total from the records takes only the part inside the period.** So it reads from one hour
  before the period on, and equals the total of the summaries.
- **A record can begin later than it says.** Some routers name the start of the whole flow in each record. The column
  `before_ms` has the time that the record before covers, and the amounts go to the time after it. `flod` learns once
  which routers do so. It knows the last record of a flow for two active timeouts, and only while it runs. Without that one, the record covers the last
  active timeout before its end.
- A record longer than one hour is spread over its last hour, counts its flow in the first
  minute of that hour, and is reported. It means a wrong timeout or a wrong clock.

### Written once

Each batch has a number. A batch that is sent again changes nothing, in the records and in
every summary. The batch also holds which range numbers were lists of providers when its flows
arrived.

**The collector asks before it sends again.** One insert holds one table and one partition, so
it is stored whole or not at all. Batches go in order. After any error, and at each start, the
collector asks each table and partition whether it has a row of this batch or a later one,
and sends only what is missing. In the trial every total was right after 394 kills of the
database, and after sending everything twice.

**ClickHouse's own deduplication is not used.** It notes a batch before it stores it. A server
that is killed between the two then calls the batch a double, and it is lost: 3 inserts in
324 kills. Materialized views rest on the same mechanism.

**Numbers never begin again.** A new number is above the highest one in the spool and in every
table of the flow database for this collector. A spool can begin new: on a new disk, on a new
server, or after a power loss. Then the collector asks the tables, and when they do not answer it
begins at the time in ms, which is higher than any number before. With a low number, the question
above would call new flows stored, and they would be lost without an error.

**The measures of the routers wait in the spool too,** with coverage and events. Else a database
that was away for 10 minutes would leave a gap in coverage, although no flow is missing.

**A rebuild holds the delivery** while it copies the last rows and puts the new table in place. Its rules are in
[`0002_summaries.sql`](../../contract/clickhouse/0002_summaries.sql).

**A rebuild corrects the records of a day first, and its totals after them.** One that ends between the two leaves the day in the
table `half_day`. Each answer about that time is incomplete until a rebuild of that day has ended well.

**A flow database that lost flows gets them again as they were on their arrival.** So each correction that was done since then begins again
by itself.

**The spool holds flows with their facts added,** not packets. A batch that is sent again after
a change of the settings must have the same rows as before.

## Direction

- **Inbound and outbound are seen from the selected site.** Outbound: the source is in the
  selection. Inbound: the destination is.
- **With no site selected,** the field sites are the selection, and data centers are the
  other end. Traffic without a field site still shows, so that the total stays true: the near
  end is then the data center or gateway, else the enterprise address whose site is not known.
  Where both ends rank the same, the flow is outbound of its sender.
- **Both ends selected:** the flow shows once, as outbound of its sender. Where the selection names
  a near and a far end and both ways fit, the end with the higher rank is near.
- **For an interface,** inbound is traffic that arrives on it, and outbound is traffic that
  leaves by it. The page names which of the two meanings it uses.
- **Other selections** (a label, a host, an organization), and what a router stands for:
  [`contract/query.md`](../../contract/query.md).

## Interface roles

One list for the collector, the pages and the CSV:

| Role | The far side is | Traffic that arrives |
|---|---|---|
| `hosts` | Users or servers | Counted |
| `cloud` | A cloud network | Counted |
| `firewall` | The Internet firewall, seen from inside | Counted when the source is outside the enterprise, or at a site that lies behind this firewall. Such a source counts on no other role |
| `wan` | The WAN | Kept |
| `router` | Another router of the enterprise: a core, a hub, a peer | Kept |
| `tunnel` | The far end of a tunnel that this router ends. Its outer packets arrive on another interface | Kept |
| `outside` | The Internet, seen from outside the firewall | Outside totals only |
| `unused` | Nothing | Kept, and reported |
| `not-set` | Not known yet | Kept, and listed on the Data quality page with its volume |

**Every interface of an Internet edge router has the role `outside`,** also the one that faces
the firewall. With the role `firewall` there, all outbound Internet traffic would count twice.
The one exception is a link between two such routers, with the role `router`: else a packet that
crosses both adds to the outside totals twice.

**A port to the Internet at a site has the role `firewall`,** also where the router itself
translates the addresses.

**The interface index of a record is looked up by the time when the router sent it,** corrected by
its measured clock, also where that is wrong by less than 5 seconds. When a changed index is published late, the records in between have the role of the
old one. So the worker rebuilds the marks from that time on.

**An interface says whether it is measured as traffic arrives, which is usual, or where it leaves the router** ([counting](counting.md#measured-where-it-leaves)). The role holds for both.
The published settings have it only where it is not the usual way, as `"measured": "leaving"`.

A router with an interface whose role is `hosts`, `cloud` or `firewall` is a *counting
router*. When it is silent, totals are incomplete.

## Interface counters

flo keeps the byte counters of each interface that has a circuit, every 5 minutes, from
vakr or its own SNMP. The interface page shows them beside the flows, with the part that
flows do not explain. Counters include framing and flow records do not, so the page
allows for it (R-10).

## Coverage

For every site, minute and direction, flo stores whether the routers that count its traffic
were reporting, and the share of records lost on the way. Each answer to a query carries
this, so a page can show a gap as a gap.

- **Outbound traffic of a site** is counted by the site's own counting routers. For a site behind the firewall of another
  one, such as a DMZ or a VPN, it is counted by the routers there with an interface of the role `firewall`, and by no router of its own. When that
  gateway has no such interface, 0 routers are expected. A minute keeps the sites that it had: a new setting does not change it.
- **Inbound traffic** is counted where it entered: nearly all of it at data centers and
  gateways. So its coverage is that of their counting routers, the site's own too when it is one. For a field site with a line
  of its own to the Internet, it is also that of its routers with an interface of the role firewall.
  The part that comes from other field sites follows those sites, and their own rows say so.
  [`contract/query.md`](../../contract/query.md#coverage) says which rows an answer reads.
- **A router reports** when any packet came from it in the last 3 minutes. A quiet router still
  sends templates, so quiet is not silent. When the 3 minutes have passed, the collector writes
  them again as silent: else each outage would begin with 3 minutes that look complete. A router that was silent when the
  collector stopped stays silent after the start, until a packet comes.
- **A pause that ends with a restart is a time without reports,** by the second: the numbers of the router begin again, so they
  do not say what is missing. flo takes it for what the router usually sent in such a time, in the minutes before.
- **A router is one router,** however many observation domains it has, such as one for each line card. It reports when one
  of them does, and its share is that of all its records together. **When one of 4 domains is silent, a quarter of the
  router is missing,** and an event says so: nobody knows what the domain had to say. A domain that never brought a flow, or
  whose last records nearly all came from another domain too, is never missed. A domain that was silent for a day is forgotten, with an event.
- **These lower the share too:** records without a template, packets that cannot be read, records without the input
  interface, the bytes, the packets, the start or the end (flo stores them, and nothing can count them), records
  given up because the spool was full, records from an interface without a role, and sampling. A record
  that also holds the way back of its conversation (RFC 5103) counts as two, one of them missing: flo reads the way out only. A
  router that meters traffic only at the end that does not count has the share 0: as it leaves, as a rule. `internal/exporter/lacks.go` has all that flo cannot count as a router
  sends it.
- **When the clock of the collector goes ahead at once,** nobody measured the minutes in between. They get no row, and the rows
  that an earlier run wrote for them stay.
- **A minute without a row has no coverage:** the collector did not run, its measures still wait in the spool, or the site had
  no counting router yet. `collector_1m` tells the last one from the other two.
- A site without a counting router has an outbound row only while some router sees traffic from
  it: 0 routers expected, share 0. So a total says that it lacks the sites that are not
  connected yet. The page of the site says that nothing measures what leaves it.
- **After a role is set, or a firewall for a site, and old flows are counted again,** the worker writes the coverage of that
  time again too, for all sites by the settings of now. So it also gives a new mark to all that the sites behind a firewall sent in that
  time: two routers report such a packet, and their marks must go by the same settings. For the same reason it gives a new mark to all records of a site where one still goes by
  another way of measuring. What a record lacked is counted as it came: a record that counted nowhere then, and counts now, lacks nothing in the coverage of old minutes.

## Settings (PostgreSQL)

| Entity | Main fields |
|---|---|
| Region | name, code, hirdir key |
| Site | code, name, region, kind (field site, data center, Internet gateway), latitude, longitude, the sites whose firewalls it lies behind, hirdir key |
| Location | site, name. Information only |
| Router | name, sending address, site, location, position, hirdir key, vakr ID, where its interface names come from, state (accepted, ignored, retired). A waiting sender is not here: the flow database lists it |
| Interface | router, name, description, speed, role, where it is measured, the sites whose traffic enters there, default class. Its index has rows of its own, **each with valid from and valid to**: the interface stays the same when the router renumbers |
| Circuit | name, carrier, rate in, rate out, main or backup, interface |
| Address range | prefix, source, site, scope, class, organization, function, `overrule`, expires |
| Organization | code, name, parent |
| Label | name, ranges |
| Group | name, what it includes, what it leaves out |
| Provider list | name, source, ranges, last update |
| Category and rules | name, color, order; for each rule: DSCP, protocol and ports, ranges, provider list, application name |
| Dashboard and panels | name, owner, shared or personal, or built in with a key and no owner; for each panel: query, visual, size, order |
| Share link | short code, page, selection, time, versions of its groups, to say when one has changed |
| Account | sign-in name, shown name, role, state, password hash |
| Session, service token, display token | owner, hash, expiry, last use. A service token has no account, so it owns no dashboard |
| Tag | name, rules, start and end if any, state |
| Dashboard version | dashboard, number, author, content |
| Investigation | title, ticket number, author, pinned queries with their time, notes |
| Alert rule and alert | kind, selection, limit, minimum; opened, closed, cause, seen by |
| Enterprise server | name, note, since, until, source, counted since; for each entry: range, protocol, ports, whether it is public at its own address ([servers](servers.md)) |
| Connection | name, kind, what comes out inside, whether it hides addresses; for each tunnel: the addresses of the gateway, the other end, where it ends, its use, its ports ([VPN and partners](vpn.md)) |
| Check limit | which one, and its number. Only those that an admin changed ([limits](first-week.md#limits-of-the-checks)) |
| Proposal turned down | the interface, and the role that it had ([First week](first-week.md#proposals-where-the-traffic-is-measured)) |
| Published server | the server it belongs to, name, public address and port, server address and port, site, valid from, valid to |
| Source and conflict | kind, address, last good run; range, field, both values |
| SNMP credential | name, version, user, level; the secrets sealed for `flo-worker`, never shown again |
| Watched or threat range | prefix, class, owner, reason, expires. Those from a CSV too |
| Settings version | number, author, time, change, the published file |
| Audit record | who, when, what, before, after |
| Job | kind, state, started, ended, result |

A deleted or disabled object keeps its row, so history still has its name. Each object has a
revision that grows with each change. A change names the revision that it began with, so two
people never overwrite each other unseen.

**A range gets its number when the settings are published.** The number is never used again, also
not after an older copy of the database is put back
([rule](../../contract/README.md#numbers-after-a-restore)).
The ranking of sources lives in one package, which the imports and the collector share.

The collector never reads PostgreSQL while flows arrive. `flo-api` and `flo-worker` publish a
checked settings file with a version. `flod` looks for a newer one every 2 seconds, loads it, and
keeps the last good one on disk. The database saves a version first, and only then does its file
get into its place, both under one lock. So `flod` never counts flows by settings that nobody has,
also when PostgreSQL ends in the middle of a change. Each minute `flo-worker` compares the two, and
writes the file again when it differs.

**An interface that nothing names still gets a row,** called `ifIndex3` for index 3, when flows name
it. Else nobody could give it a role, and its traffic would stay out of the totals unseen.

## Organizations

An organization is a business unit, a tenant or a partner that uses the network. Reports
answer "which organization uses the network, and to reach what?"

**A CSV import defines them.** Admins can also add, change and assign them in the web
interface. Operators and read-only accounts see and filter by them.

```csv
code,name,parent
ops,Operations,
ops-field,Field operations,ops
partner-a,Example partner,
```

Ranges name their organization by its code, in the address CSV:

```csv
prefix,site,organization
192.0.2.0/25,S01,ops-field
192.0.2.128/26,S01,partner-a
2001:db8:42::/48,S01,ops
```

- **The smallest range wins,** as for every other fact. ([addresses](addresses.md))
- **An unknown code stops the import,** and the message names the line. Nothing is half
  imported.
- **An import shows its changes first:** added, changed, removed, and how much traffic of
  the past day moves.
- **An edit in the web interface counts as a CSV entry.** If a later import would replace
  it, flo shows both and asks.
- **No organization is a value too.** "No organization" shows in each report, with its
  share, so the gap is plain.
- **A parent includes its children.** A filter on `ops` shows `ops-field` too.
- No names of people belong in this file.

Later: an interface can name an organization for traffic whose addresses overlap others.
