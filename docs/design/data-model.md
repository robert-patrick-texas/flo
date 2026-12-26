# Data model

What flo stores, and when each fact is added. The tables are in
[`contract/clickhouse`](../../contract/clickhouse) and [`contract/postgres`](../../contract/postgres),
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

**A new, smaller range is the exception.** Flows stored before it carry the number of the
larger range. Until the worker has rebuilt the summary, a filter on the new range reads the
detail records, and the page says so.

## Flow records (ClickHouse)

One table, `flow`, one partition for each day, kept 10, 15 or 30 days.

| Group | Columns |
|---|---|
| Origin | router, observation domain, collector, batch |
| Time | start, end, exported, received, stored; the clock shift, if one was used; and `time`, where the record counts: the start, corrected by the shift |
| Ends, for source and for destination | address, port, range number, site, scope, class, AS number |
| Network | IP version, protocol, TCP flags, DSCP, VRF, next hop |
| Amount | bytes, packets |
| Interfaces | input, output, role of the input interface |
| Meaning | category, the rule that chose it, the application that the router named, who started it, tags |
| Counting | the mark: counted, kept, outside or extra |
| Versions | version of the settings used |

**Sort order:** 5 minutes, mark, source site, destination site, source address, destination
address. It took 27 bytes a record in the trial, against 35 when sorted by router, and most
questions were faster. Each of the two addresses has a bloom filter index: a rare address
over 10 days takes about 0.1 seconds, and 1.3 to 1.7 without the index.

**A class is a set.** A partner can also be watched, so the class is one bit for each. A chart
with one class for each address uses the first in the order threat, watched, extranet,
internal, internet.

**A router's clock can be wrong.** When it differs from the collector's by more than 60
seconds, flo stores the difference as the clock shift, uses it in every summary and page, and
reports the router. The start and end stay as the router sent them. A record whose corrected
end is still over a day before its arrival, or in the future, has a time of no use: the shift
then puts its end at its arrival, and the router is reported. Tests give the
collector a clock of their own, so that a made-up day can be sent in minutes.

## Summaries

Narrow summaries, written with the same batch as the records:

| Summary | Steps | One row for each | Holds |
|---|---|---|---|
| `interface` | 1 minute, 1 hour | router, interface, direction, category, DSCP | Every record, counted or not, but *extra* ones ([counting](counting.md#cases-that-break-the-simple-rule)) |
| `site_pair` | 1 minute, 1 hour | source site, destination site, category, who started it | Counted records |
| `range_pair` | 5 minutes, 1 hour | source range, destination range, the two sites, category, who started it | Counted records |
| `outside` | 5 minutes, 1 hour | mark, site, direction, provider list, AS number, category | Records with an end outside: the counted ones, and beside them those seen outside the firewall |
| `host_5m` | 5 minutes | site, enterprise host, direction | Counted records |

Each holds bytes, packets and flows, the collector, and the highest batch number in the row.
Each has its own table for each step, such as `site_pair_1h`, written from the same batch.

| Kept, unless an option says otherwise | Days |
|---|---|
| Flow records | 10 |
| Steps of 1 and 5 minutes | 30 |
| Steps of an hour | 400, and 90 for `range_pair` |

**Why hours have tables of their own.** With 25 questions at once over 10 days, 95 of 100 took
under 14.2 seconds from the minutes, and under 4.4 from the hours.

**Why the sites are in a range pair.** One table then answers any mix of site, label, organization,
group and application. A range leads to one site, so they add almost no rows. In 100 million
made-up records of one day, the sites, who started it and the collector added no more than 400
rows to 26 million, and 6.5% to the size. There, the client always started the conversation;
real traffic can add more.

**Hosts contacted are counted from the records.** A sketch in `host_5m` was 80 to 98% of its
size. Outside addresses are not in it: there can be millions.

**A record is in `outside` once.** With its destination outside, it is outbound of its source's
site. Else, with its source outside, it is inbound of its destination's site.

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
- A record longer than one hour is spread over its last hour, counts its flow in the first
  minute of that hour, and is reported. It means a wrong timeout or a wrong clock.

### Written once

Each batch has a number. A batch that is sent again changes nothing, in the records and in
every summary.

**The collector asks before it sends again.** One insert holds one table and one partition, so
it is stored whole or not at all. Batches go in order. After any error, and at each start, the
collector asks each table and partition whether it has a row of this batch or a later one,
and sends only what is missing. In the trial every total was right after 394 kills of the
database, and after sending everything twice.

**ClickHouse's own deduplication is not used.** It notes a batch before it stores it. A server
that is killed between the two then calls the batch a double, and it is lost: 3 inserts in
324 kills. Materialized views rest on the same mechanism.

**The spool holds flows with their facts added,** not packets. A batch that is sent again after
a change of the settings must have the same rows as before.

## Direction

- **Inbound and outbound are seen from the selected site.** Outbound: the source is in the
  selection. Inbound: the destination is.
- **With no site selected,** the field sites are the selection, and data centers are the
  other end. Traffic without a field site still shows, so that the total stays true: the near
  end is then the data center or gateway, else the enterprise address whose site is not known.
  Where both ends rank the same, the flow is outbound of its sender.
- **Both ends selected:** the flow shows once, as outbound of its sender.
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
| `firewall` | The Internet firewall, seen from inside | Counted when the source is outside the enterprise |
| `wan` | The WAN | Kept |
| `router` | Another router of the enterprise: a core, a hub, a peer | Kept |
| `outside` | The Internet, seen from outside the firewall | Outside totals only |
| `unused` | Nothing | Kept, and reported |
| `not-set` | Not known yet | Kept, and listed on the Data quality page with its volume |

**Every interface of an Internet edge router has the role `outside`,** also the one that faces
the firewall. With the role `firewall` there, all outbound Internet traffic would count twice.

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

- **Outbound traffic of a site** is counted by the site's own counting routers.
- **Inbound traffic** is counted where it entered: nearly all of it at data centers and
  gateways. So its coverage is that of their counting routers. The part that comes from other
  field sites follows those sites, and their own rows say so.
- **A router reports** when any packet came from it in the last 3 minutes. A quiet router still
  sends templates, so quiet is not silent.
- **A minute without a row has no coverage:** the collector did not run.
- A site without a counting router has no outbound row. Its page says that nothing measures
  what leaves it.

## Settings (PostgreSQL)

| Entity | Main fields |
|---|---|
| Region | name, code, hirdir key |
| Site | code, name, region, kind (field site, data center, Internet gateway), latitude, longitude, hirdir key |
| Location | site, name. Information only |
| Router | name, sending address, site, location, position, hirdir key, vakr ID, where its interface names come from, state (accepted, ignored, retired). A waiting sender is not here: the flow database lists it |
| Interface | router, name, description, speed, role, default class. Its index has rows of its own, **each with valid from and valid to**: the interface stays the same when the router renumbers |
| Circuit | name, carrier, rate in, rate out, main or backup, interface |
| Address range | prefix, source, site, scope, class, organization, function, `overrule`, expires |
| Organization | code, name, parent |
| Label | name, ranges |
| Group | name, what it includes, what it leaves out |
| Provider list | name, source, ranges, last update |
| Category and rules | name, color, order; for each rule: DSCP, protocol and ports, ranges, provider list, application name |
| Dashboard and panels | name, owner, shared or personal; for each panel: query, visual, size, order |
| Share link | short code, page, selection, time, versions of its groups |
| Account | sign-in name, shown name, role, state, password hash |
| Session, service token, display token | owner, hash, expiry, last use |
| Tag | name, rules, start and end if any, state |
| Dashboard version | dashboard, number, author, content |
| Investigation | title, ticket number, author, pinned queries with their time, notes |
| Alert rule and alert | kind, selection, limit, minimum; opened, closed, cause, seen by |
| Published server | name, public address and port, server address and port, site, valid from, valid to |
| Source and conflict | kind, address, last good run; range, field, both values |
| SNMP credential | name, version, user, level; the secrets encrypted, never shown again |
| Watched or threat range | prefix, class, owner, reason, expires |
| Settings version | number, author, time, change, the published file |
| Audit record | who, when, what, before, after |
| Job | kind, state, started, ended, result |

A deleted or disabled object keeps its row, so history still has its name. Each object has a
revision that grows with each change. A change names the revision that it began with, so two
people never overwrite each other unseen.

**A range gets its number when the settings are published.** The number is never used again.
The ranking of sources lives in one package, which the imports and the collector share.

The collector never reads PostgreSQL while flows arrive. `flo-api` and `flo-worker` publish a
checked settings file with a version. `flod` looks for a newer one every 2 seconds, loads it, and
keeps the last good one on disk.

**An interface that nothing names still gets a row,** called `if3` for index 3, when flows name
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
