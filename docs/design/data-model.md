# Data model

What flo stores, and when each fact is added. The first build step turns this page into
the SQL files and Go types that every other part uses. Column names and sort orders marked
[TRIAL] are settled there, by measurement.

## Rules

- **One stored record for each record that a router sent.** Raw fields never change.
- **A record is counted or it is not.** The mark is set on arrival, from the role of the
  input interface. ([counting](counting.md))
- **Numbers, not names, in flow records.** Sites, routers, interfaces, ranges and
  categories have a number that is never used again. Names can change; numbers don't.
- **Everything a person can create has a fixed ID.** The prototype uses names as keys. The
  product must not.
- **Times are stored in UTC.**
- **Unknown is a value of its own.** It is never 0 and never blank.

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

1. an enterprise, partner, watched or threat range from any source, labels included
2. else the provider whose published list holds it, such as Microsoft 365: one number for
   each list, not for each range in it
3. else "other Internet"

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
| Time | start, end, exported, received, stored; and the clock shift, if one was used |
| Ends, for source and for destination | address, port, range number, site, scope, class, AS number |
| Network | IP version, protocol, TCP flags, DSCP, VRF, next hop |
| Amount | bytes, packets |
| Interfaces | input, output, role of the input interface |
| Meaning | category, the rule that chose it, who started it, tags |
| Counting | counted, kept or outside |
| Versions | version of the settings used |

Sort order [TRIAL]: by 5 minutes, then router, or by 5 minutes, then site. Searches for one
address need an index of their own.

**A router's clock can be wrong.** When it differs from the collector's by more than 60
seconds, flo stores the difference as the clock shift, uses it in every summary and page, and
reports the router. The start and end stay as the router sent them. Tests give the
collector a clock of their own, so that a made-up day can be sent in minutes.

## Summaries

Narrow summaries, written with the same batch as the records:

| Summary | Step | One row for each | Holds | Kept |
|---|---|---|---|---|
| `interface_1m` | 1 minute | router, interface, direction, category, DSCP | Every record, counted or not | 400 days |
| `site_pair_1m` | 1 minute | source site, destination site, category, who started it | Counted records | 400 days |
| `range_pair_5m` | 5 minutes | source range number, destination range number, category | Counted records | 90 days |
| `outside_5m` [TRIAL] | 5 minutes | site, provider list or AS number, category | Counted records with an end outside the enterprise | 400 days |
| `host_5m` [TRIAL] | 5 minutes | host, direction | Counted records, with a sketch of the hosts contacted | 30 days, if it is small enough to keep |

Each holds bytes, packets and flows. After 30 days, the 1-minute rows may be joined to
hourly ones. Each period is a setting.

**Why a site pair.** A flow from Site 01 to Site 02 belongs to both. One row for the pair
lets either site show it, and a total over both still counts it once.

**Why a range pair.** Groups, labels and organizations are made of ranges. Without this
summary, the Enterprise and Internet buttons would read every stored record.

### Bytes are spread over time

A record covers a period, often 60 seconds. Its bytes and packets go to the minutes
between its start and its end, in proportion. Without this, a steady transfer looks like a
row of spikes.

- **The parts add up to the record exactly.** The last minute takes the remainder.
- **A flow counts once,** in the minute where it starts.
- A record longer than one hour is spread over its last hour and reported. It means a wrong
  timeout or a wrong clock.

### Written once

Each batch has a number. A batch that is sent again changes nothing, in the records and in
every summary. The first trial must prove this for a crash at each step.

## Direction

- **Inbound and outbound are seen from the selected site.** Outbound: the source is in the
  selection. Inbound: the destination is.
- **With no site selected,** the field sites are the selection, and data centers are the
  other end.
- **Both ends selected:** the flow shows once, as outbound of its sender.
- **For an interface,** inbound is traffic that arrives on it, and outbound is traffic that
  leaves by it. The page names which of the two meanings it uses.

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
| not set | Not known yet | Kept, and listed on the Data quality page with its volume |

## Interface counters

flo keeps the byte counters of each interface that has a circuit, every 5 minutes, from
vakr or its own SNMP. The interface page shows them beside the flows, with the part that
flows do not explain. Counters include framing and flow records do not, so the page
allows for it (R-10).

## Coverage

For every site and minute, flo stores whether the routers that count its traffic were
reporting, and the share of records lost on the way. Each answer to a query carries this,
so a page can show a gap as a gap.

## Settings (PostgreSQL)

| Entity | Main fields |
|---|---|
| Region | name, code, hirdir key |
| Site | code, name, region, kind (field site, data center, Internet gateway), latitude, longitude, hirdir key |
| Location | site, name. Information only |
| Router | name, sending address, site, location, position, hirdir key, vakr ID, state (waiting, accepted, ignored) |
| Interface | router, name, index, description, speed, role, **valid from, valid to** |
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
| Settings version | number, author, time, change |
| Audit record | who, when, what, before, after |
| Job | kind, state, started, ended, result |

A deleted or disabled object keeps its row, so history still has its name.

**A range gets its number when the settings are published.** The number is never used again.
The ranking of sources lives in one package, which the imports and the collector share.

The collector never reads PostgreSQL while flows arrive. `flo-api` publishes a checked
settings file with a version. `flod` loads it, and keeps the last good one on disk.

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
