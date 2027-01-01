# Components and dashboards

flo is five components built on one data model and one query engine. The web interface, CLI and TUI all send the same query to the API, so the same question returns the same number everywhere.

```mermaid
flowchart LR
  R[Routers: NetFlow v9, IPFIX] --> C[flod: collector]
  C --> CH[(ClickHouse: flow records, summaries)]
  PG[(PostgreSQL: settings, users, dashboards, audit)] -. published settings .-> C
  CLI[flo: CLI and TUI] --> API[flo-api: one query engine, access rules]
  WEB[Web interface] --> API
  API -- read only --> CH
  API <--> PG
  W[flo-worker: imports, jobs] <--> PG
  W --> CH
  A[Address data: IPAM, CSV, ASN] --> W
```

The collector keeps its last settings on disk, so it runs when the API or PostgreSQL is down.


Three rules keep the parts independent:

- **One query engine.** Counting rules live in the collector and the API, never in a chart or a CLI command.
- **One path for changes.** Every setting change is validated, versioned and logged through the API. The collector loads the last published version.
- **Separate permissions.** The collector can write flows but not read user accounts. The API can read flows but not change them. Only the worker can open the credentials for Infoblox and other sources, and only it can rebuild summaries. [Each one has a system user of its own](../../contract/README.md#who-runs-as-whom).

## 1. Flow collector

`flod` is a Go service that runs on each collector VM.

| Stage | What it does | What it must handle |
| --- | --- | --- |
| Listen | Receives UDP on 2055 and 4739 from approved routers only | Bursts, kernel drops, one busy router overloading one worker |
| Decode | flo reads the headers, the sets and the flow records of NetFlow v9 and IPFIX, and GoFlow2 the templates and the option data | Templates kept per router and observation domain, and saved to disk for restarts |
| Normalize | Turns Cisco and Junos records into one format | Different fields, timestamps and interface numbering |
| Process | Drops duplicate exports; adds site, address scope and class, interface role, application and ASN; sets the `counted` flag | Lookups from memory, tagged with the settings version used |
| Spool | Writes to local disk before the database | Database outages and restarts |
| Store | Sends large batches to ClickHouse | Safe retries without double inserts |

**Why flo reads the flow records itself.** On one core it is five times as fast as GoFlow2 for
all, makes one allocation where GoFlow2 makes 45, and sees a record that is cut short, which
GoFlow2 passes on without an error. Guards around GoFlow2, each found by a test:

- The template store refuses a template with a field of no length, more than 128 fields, or a
  flow record under 8 bytes, and more than 1,024 templates for one router. One packet of 9,000
  bytes made GoFlow2 take 243 MB without this.
- flo compares the field count in a template with the bytes that are left before GoFlow2 sees
  it, and drops unknown senders before decoding.
- The store never answers GoFlow2 with an error, because GoFlow2 then drops the rest of the
  packet. It counts the refusal.
- **A record is read with the template of its own time.** A packet that comes late, after a change of
  its template or after a restart of the router, is read with the one from before. A set that does
  not fit its template waits for the next one: the router may have changed it while nothing arrived.
  It does not fit when it ends in more than padding, or when a record says what cannot be, such as
  more bytes than its packets can hold.
- A withdrawn data template leaves the store. A withdrawn options template, or a set number from 4
  to 255, stops GoFlow2 in the middle of a packet. flo walks the sets itself, so it reads the rest of
  such a packet, and counts only a set with a number from 4 to 255 as broken.

**Keep each router on one worker.** Linux spreads UDP packets by hashing their headers, which is [uneven when there are few senders](https://github.com/akvorado/akvorado/blob/main/console/data/docs/81-internals.md). Spreading packets at random would separate templates from their data. So each registered router has a worker of its own, and Go shares the processor cores among the workers.

The collector also reports on itself for every router: records per second, sequence gaps, missing templates, clock offset and time since last export.

## 2. CLI and TUI

`flo` is one binary for engineers working over SSH. It covers four jobs:

| Job | Examples |
| --- | --- |
| Query | Top hosts, applications and conversations; compare two periods; list raw flows for a host |
| Control | Collector status, drain, restart and replay a spool |
| Configure | Preview, apply and roll back sites, prefixes, interface roles and applications; run IPAM imports |
| Check | Router health, unclassified interfaces, flow bytes against SNMP counters |

```
flo top hosts --site S01 --last 1h
flo top apps --site S01 --last 1h --with yesterday
flo flows --host 192.0.2.25 --last 15m --output json
flo routers health
flo explain --interface s01-r01:Te0/0/0 --at 10:05
flo compare apps --site S01 --last 1h --with yesterday
flo explain 192.0.2.73
flo import interfaces interfaces.csv --plan
flo import ranges prefixes.csv --plan
flo import infoblox --plan
flo import history
flo import rollback 42
flo audit clear --before 2026-06-01 --dry-run
flo flows remove --before 2026-12-20 --dry-run
flo names clear --range 192.0.2.0/24 --dry-run
flo firewall extract running-config.xml
flo spool status
flo tui
```

- **Settings can be files.** Interface roles and prefixes can live in Git as CSV files. `--plan` shows what will change, including how many past records would be counted differently.
- **Output suits scripts.** Every command supports table, JSON, JSON Lines and CSV output, with stable exit codes. Only `flo check health` has one form: the line of Nagios. JSON Lines and CSV hold only rows: the notes, such as the coverage, go to standard error.
- **Local mode.** On a collector VM, status and drain work without the API, for use during an outage.
- **TUI screens:** overview, router health, top-N with pivot, host detail and interface detail. The TUI leaves Sankey diagrams and dashboard building to the web.

## 3. Web API

`flo-api` is a Go service that also serves the web interface files.

| Area | Provides |
| --- | --- |
| Query | One endpoint for totals, time series, rankings, matrices and Sankey links |
| Flows | Paged raw records, and background export for large results |
| Live | Streamed updates for wall displays and the TUI |
| Dashboards | Saved dashboards, panels, investigations and notes, with versions |
| Settings | Sites, prefixes, roles, applications, with preview, publish and rollback |
| Health | Router coverage, data freshness and collection loss |
| Access | Local accounts and roles, service tokens and audit log. Single sign-on comes later |

One query shape covers almost every chart. [`contract/query.md`](../../contract/query.md) explains
its words and lists the fields:

```
{
  "view": "counted",
  "kind": "ranking",
  "measure": "bytes",
  "group_by": ["near.site", "app", "far.as"],
  "selection": [
    { "field": "far.scope", "values": ["internet"] },
    { "field": "near.region", "values": ["101"] }
  ],
  "time": { "last": "1h" },
  "compare": { "with": "day-before" },
  "limit": 20
}
```

The selection is a list of terms and not a text, so it is the same thing as the chips on a page,
and nothing typed reaches the database. `search` takes text in the words of the search box.

`view` is required to be one of three values: `counted` for enterprise totals, `interface` for what a chosen set of routers or interfaces saw, or `outside` for the Internet edge. This stops a chart from adding router observations together by accident.

- **Protection.** Each query has a row, memory and time limit. Long ranges use summaries automatically, and the response says which resolution was used.
- **Access rules apply here,** not in the browser, so an account has the same limits on the command line. No account is limited to one site yet (D-53).
- **Every response carries coverage.** If a router was silent during the period, the result says so.
- **OpenAPI contract.** The TypeScript client is generated from it, and other tools can use the same contract.

## 4. Web interface

The web interface should open on an answer, not a query form. Each perspective is a ready-made page, and every number on it can be clicked to go deeper.

| Perspective | Question it answers | Main visuals |
| --- | --- | --- |
| Enterprise | What is normal, and what changed today? | Traffic over time, site heatmap, biggest changes |
| Site | Who and what is using this site’s capacity? | Application area chart, top hosts, Sankey to destinations |
| Host | What does this host talk to? | Address search, conversations, relationship graph, new destinations |
| Application | Who depends on this application, and from where? | Site-by-application heatmap, server list, trend |
| Interface | What filled this circuit? | SNMP utilization with flow breakdown, DSCP mix |
| Internet and cloud | Which providers and networks do we depend on? | Waffle by provider, site to ASN Sankey, extranet against Internet, outside totals |
| Relationships | Which groups talk to which? | Site matrix, group-to-group Sankey |
| Security patterns | Which hosts behave unusually? | Threat and watched contacts, fan-out scatter plot, hour-by-day heatmap, rare ports |
| Path | Which routers carried this traffic? | Hop-by-hop path, inbound against outbound route |
| Data quality | Can I trust these numbers? | Router coverage grid, flow against SNMP, unclassified share |

### One selection, every view

Operators work in two directions: search first and then look at graphs, or start at a router and work toward the hosts. Both use the same selection, which stays in place as they move between graphs, conversations and dashboards.

| Narrow by | Example | Where it comes from |
| --- | --- | --- |
| Site | Site 01 | Router and site inventory |
| Router, one or several | s01-wan-r01 and s01-wan-r02 | Router and site inventory |
| Interface, one or several | s01-wan-r01 Te0/0/0 | Router exports and SNMP |
| Label | Contractors | CSV and Infoblox ranges |
| Address, range, host or port | 192.0.2.0/24 port 445 | Typed by the operator |
| Anything clicked in a graph | Backup | The graph |

Several values of one term widen the selection, and each further term narrows it: two routers in one term, plus Contractors, means contractor traffic seen by either router. In the search box, a comma stands between the values of one term ([contract](../../contract/query.md#the-search-box)). Each step can be undone.

### Combining routers

A site with two routers often sends traffic out through one and receives it through the other. Each router then sees half of the conversation. Selecting both joins the halves.

| Selected routers | How flo combines them |
| --- | --- |
| Side by side, such as two routers at one site | Add them, using only their WAN interfaces so traffic passing between the pair is not counted |
| In a row, such as a site router and a data center router | Count each direction of a conversation once, using the router with the most complete record |
| Either side of a translating firewall | Do not combine. The addresses differ, so the records cannot be matched |

- **Show what is missing.** When conversations show only one direction, say how many and offer to add the router that carried the other.
- **Judge capacity per interface.** A pair can look half empty while one of its circuits is full.
- **Use each router’s own records.** The `counted` flag serves enterprise totals. A router view must also read records marked as kept, or it would show almost no inbound Internet traffic at a site.
- **Who started it is less certain.** When the two directions come from different routers, start times are only comparable if both clocks are synchronized. Otherwise flo uses the ports.

### Conversations and direction

Routers export each direction as its own record. flo joins the two into one conversation, such as A:51234 ↔ X:443, and answers two separate questions about it.

| Question | Choices | Why it matters |
| --- | --- | --- |
| Which way did the bytes go? | Inbound to the site, outbound from the site | Fills one side of a circuit or the other |
| Who started it? | Started at the site, started outside | Separates staff browsing from outsiders reaching a site server |

Keeping them separate matters because a download is inbound traffic in a conversation started at the site. A single “to” or “from” label hides that.

**How to draw it**

| View | Use it for |
| --- | --- |
| Mirrored: inbound above the zero line, outbound below, on one scale | Default. Shows both directions and their relative size at each moment |
| Two charts, one above the other, on one time axis with separate scales | When one direction is so small that the mirror flattens it |
| Total: both directions added | Ranking hosts and applications by volume |

Side-by-side charts are left out because the times no longer line up. Never compare the total with a circuit limit: a full-duplex circuit has a separate limit each way.

**How flo decides who started it**

1. Compare the start times of the two directions as recorded by the same router, which avoids clock differences between routers. The earlier one started it.
2. If only one direction was seen or the times tie, use the ports: the side on a well-known service port is the server. Two starts less than a second apart are a tie, because NetFlow v9 gives the time of a packet in whole seconds.
3. If neither settles it, label it unknown and show how much traffic that covers.

The collector makes this decision when a record arrives and stores it, so summaries can use it. It remembers recent conversations in a table with a limit. When the other direction has already arrived, it compares the start times. When it has not, it uses the ports. So the two directions can disagree: a page that joins them shows the answer of the record that arrived last. This follows the [IETF model for two-way flows](https://www.rfc-editor.org/rfc/rfc5103.html), which also treats the first packet seen as the initiator. It is an estimate: a conversation already running when flo starts, or one using different routers each way, can be labeled wrongly.

### Address search

One search box takes an address, a range, a host name, a port or a class, in IPv4 or IPv6. It also suggests sites, routers, interfaces and labels, for when the address is not known. Two entries show only traffic between them.

| Question | Example |
| --- | --- |
| What is this address? | 192.0.2.77 |
| Who does this host talk to? | s01-ws-149 |
| Did these two talk? | 192.0.2.111 ↔ 198.51.100.14 |
| Who in this range used file sharing? | 192.0.2.0/24 port 445 |
| Who contacted a blocked address? | threat |
| What did partners reach? | extranet |

Results show what the address is and which source said so, both directions over time, and every conversation. Opening a conversation lists the routers that recorded it and which record was counted. Every address in the results can be searched in turn. Searches are logged, because they reveal individual hosts.

### Analysis tools on every page

- **Pivot:** regroup any chart by another field without starting again.
- **Select a time range on a chart** and every panel follows it.
- **Explain this spike:** compares the selected period with the one before and ranks what grew.
- **Compare:** previous day, same hour last week or a custom period.
- **Expand:** in the relationship graph, open one host’s neighbors at a time. Never draw the whole network.
- **Investigations:** pin charts, add notes and share a link that reopens the same view.
- **Table and export:** every chart has its numbers behind it, with CSV, JSON and PNG export.

### Moving through time and detail

| Control | What it does |
| --- | --- |
| Time slider | Shows the whole period with a movable window. Dragging the window or its edges updates every chart |
| Drag across a time chart | Zooms every chart to that time |
| Plus and minus | Zoom time charts and the map; show more or fewer items on other charts |
| Click a region, site or host | Narrows to it, and the Sankey opens the next level down |
| Trail above the title | Steps back out, such as All sites, West region, Site 01 |

- **Zooming in should add detail.** Short windows read 1-minute summaries and long ones read 5-minute or hourly summaries.
- **Dragging must feel immediate.** Moving the window reads summaries already loaded in the browser. Host-level charts refresh when the drag ends.
- **The clicked chart stays put.** A redraw never moves the chart under the pointer. Rankings, waffles and heatmaps keep their full list and highlight the choice, so the operator can pick another item without going back.

### Map

The map shows sites as circles sized by traffic and data centers as squares. Data centers that are also Internet gateways have their own shape and color. Lines show which data center carries each site’s traffic. It needs coordinates for every site, from a CSV or the site inventory.

[ESTIMATE] The map stays readable to about 100 sites. Past that, group sites by region until the operator zooms in.

## Time range and saved settings

Every page works inside one time range, shown in one time zone that an admin sets. The default zone is America/New_York. The default is today and yesterday. The address of a page holds its range, so a link or a bookmark keeps it. The browser remembers the last usual period and the theme, never exact times, and one entry in the menu of the period resets both. A page that is opened without a word about what to show, such as `/explore`, begins with that period. An address that names a selection or a period means the same for everybody. Dashboards and walls have a period of their own.

- **Presets:** last 15 minutes; last 1, 6 or 24 hours; today; yesterday; today and yesterday; last 7, 30 or 90 days. The TUI has the same.
- **Calendar:** choose a first and last day, then adjust the start and stop times. Days older than the kept flows can be chosen: the page then shows summaries, or says that nothing is known.
- **Presets move, dates do not.** A preset follows the clock. Chosen dates stay fixed.
- **Detail follows length.** A long range uses hourly points, and the page says so.
- **Browser storage is per device.** Clearing it, or using another computer, returns to the usual theme. Saving the theme to the person’s account would fix that.

## Collector health

A new router has a page of its own for its first days: [First week](first-week.md) says whether it is measured right, and what to type when it is not.

The Admin page answers one question first: is every router still sending? Silent routers are always listed on top.

| Shown | Detail |
| --- | --- |
| Flows received per second | Recent, average and peak, with a graph of the average and the highest 10 seconds |
| CPU, memory and disk space | One graph each, with a line for every collector and the database. Processor and memory have a warning at 85%. The disk has a line at the limit that holds |
| Space for the flows | Which limit holds and how near it is, what flow records and summaries take, how many whole days of records are there of those wanted, and the days until flo begins to remove data early |
| Each router | Recent, average, low, max with its time, records lost, last record and a small trend |

- **Keep the true peak.** An hourly average hides a burst that fills a buffer. Store the highest 10 seconds beside each average.
- **Loss has three places.** Gaps in a router’s sequence numbers show loss before the collector reads the packet. Kernel receive drops show how much of that happened on the server itself. A full spool shows a slow database.
- **Silent is not the same as quiet.** A small site can have few flows at night. Compare the time since the last record with the router’s own export interval.
- **To reach the limit of the disk is no fault** (D-43, D-70). flo warns when it keeps fewer days of flow records than wanted.
  `flo doctor` reports an error when flo had to shorten a summary, or when nothing more can go.
- **Watch from outside too.** A collector that is down cannot report itself. Offer the same numbers to an existing monitoring system.

## Routers

flo keeps flows only from registered routers. An admin adds a router before it sends anything, or accepts one that is already sending. A name and a site are required.

| Setting | Rule |
| --- | --- |
| Sending address | One IPv4 or IPv6 address, used by one router only |
| Site | Required, because reports by site and region need it |
| Location in the site | Optional, information only |
| SNMP | On or off, v2c or v3, over IPv4 or IPv6 |
| Address to ask | The sending address, unless another one is entered |
| Credential | The default, unless another one is chosen |

- **Unregistered senders are counted, then dropped.** The Admin page lists each address, when it was first seen and the rate being dropped. Dropped flows cannot be recovered.
- **Keep their templates.** NetFlow v9 and IPFIX records cannot be read without the template the router sends every so often. If the collector remembers templates from waiting addresses, flows count from the moment of acceptance. Limit how many addresses it remembers, so a flood of false senders cannot fill memory.
- **An address is not proof.** UDP source addresses can be forged, so registration does not replace a firewall rule that limits who can reach the collector.
- **A changed sending address looks like a new router.** After a router is replaced or its export source changes, its flows are dropped until someone acts. Alert when a registered router goes silent while a new address starts sending.
- **Deleting a router keeps its past flows.** If it still sends, it returns to the waiting list.
- **Moving a router to another site affects new flows only.** The site is stored with each flow. The region is looked up when a report runs, so moving a site to another region moves its past traffic too.

### Interface discovery

flo asks each router whose interfaces come from SNMP once a day, spread over 30 minutes. Admins can also discover one router, or any selection, at once.

- **Once a day is not enough alone.** A router can renumber its interfaces when it restarts, and flows would carry the wrong names until the next day. flo also asks again when the router’s uptime resets or a flow names an unknown interface. Turn on persistent interface numbering on the routers where it is available.
- **Keep the history.** Store each name with the dates it was valid, so old flows keep the name they had.
- **New interfaces need a role.** The role says whether an interface faces hosts, a WAN link, another router or the Internet firewall. Counting each conversation once depends on it. flo suggests a role from the description. Traffic on an interface without one is kept but left out of totals.
- **Credentials live in one place.** The first credential becomes the default. They are stored encrypted, never shown again, and only `flo-worker`, which polls, can read them. SNMP v2c sends its community as plain text, so prefer v3 with signing and encryption.

## Regions, sites and locations

A location is inside a site, and a site is inside a region. Reports, maps and dashboards use the region and the site. The location only says where a router is.

The list is kept in flo, or synced from hirdir. vakr supplies interfaces only (D-13). A sync shows its changes before it applies them. What the source supplies is edited there, not in flo. A sync never removes a site that still has routers; it lists the site for review.

## Users and roles

| Action | Read-only | Operator | Admin |
| --- | --- | --- | --- |
| Search, open dashboards, share a view, export | Yes | Yes | Yes |
| Create, edit, disable and enable labels, groups, applications and tags | No | Yes | Yes |
| Add, change and end servers, with their public addresses (D-68, D-74) | No | Yes | Yes |
| Give names to hosts, and change them (D-71) | No | Yes | Yes |
| Create and change dashboards | No | Yes | Yes |
| Delete shared objects, servers and names of hosts too | No | No | Yes |
| Import labels from a CSV | No | Yes | Yes |
| Import any other list, such as sites, ranges, servers or names of hosts | No | No | Yes |
| Clear looked-up names. Remove flow records, on the command line | No | No | Yes |
| Open the Admin page and run its commands | No | No | Yes |

- **Only listed people can sign in,** even when single sign-on knows them.
- **Admins cannot lock everyone out.** Nobody can disable, remove or demote themselves or the last admin. Keep one local admin for when single sign-on is down.
- **Disabling ends open sessions at once.** Removing someone keeps their name in the history and passes their dashboards to the admin who removed them.

### Sharing a view

Every filter, traffic group, time range, direction and chart choice fits in one link. Opening it shows the same view.

- **Two forms.** A readable link suits scripts and bookmarks. A short code, stored on the server, suits tickets and email. Prefer the short code when a filter holds an address, because links end up in browser history, mail and proxy logs.
- **A link never grants access.** The reader signs in and sees only what their own role allows. A link about watched or threat ranges is not there for a read-only account, as if nobody had made it (D-32).
- **Exact or moving time.** The sender chooses these exact times, for an incident, or the last few hours, for a daily check.
- **Links outlive the data.** After the 10 to 30 day limit, an old link opens on summaries, or says that the detail is gone.
- **Groups can change.** A link records the version of each group it uses. If the definition has changed since, the page says so and leads to its history. It shows the current one.

### Source data, export and images

The ⋯ button of a graph opens one menu. A right click opens that of the browser: see [Later](screens.md#later).

| Action | Result |
| --- | --- |
| Copy as picture | A picture ready to paste into email or a document. Where the browser gives pages no clipboard, a PNG file |
| Save these numbers as CSV | The numbers behind the graph |
| Save all rows as CSV | All matching rows, not only those on screen. The API and `flo top --export` write JSON too |
| Open at full size | The page of this graph, with its table |
| Show the flow records | The records that each router sent |

- **Images explain themselves.** Each one includes the title, selection and time range. It has the colors of the theme on the screen: for a printed page, choose a light theme first.
- **Exports follow access rules.** The API builds them, applies the person’s permissions and logs who exported what. Large exports run in the background.
- **CSV cells are made safe.** Host names come from outside flo, and Excel runs a cell that starts with = as a formula. flo adds a leading apostrophe to such text.
- **Copying needs HTTPS.** Browsers allow a page to copy images only over a secure connection. Without it, the picture is saved as a file.

### Custom dashboards

A dashboard is a saved set of panels. A panel is one API query plus a visual, so every chart that comes from the query route can be added with one click. The circuits against their rate are a look in the editor. The graph of relationships and the other panels of Insight that have a route of their own cannot go on a dashboard yet. Most of them can be pinned to an investigation: the graph and the forecast of one circuit cannot yet.

| Capability | How it works |
| --- | --- |
| Build | Drag and resize panels on a grid; start blank, from a template or from any built-in page |
| Choose visuals | Line, area, bar, table, number, heatmap, waffle, Sankey, matrix. Not built yet: relationship graph, scatter. The builder offers only those that fit the query |
| Shared controls | The selection from Explore drives every panel. A panel can also keep a selection of its own |
| Cross-filter | Click a site or application in one panel to filter the others |
| Share | Personal or shared. Each viewer sees only the data their own role allows |
| Versions | Every save is kept and can be restored; dashboards import and export as JSON |
| Wall display | Fills the window. Panels keep their order, but flo chooses new sizes that use the full width and height and keep each chart near its natural shape. A map gets a page of its own, and so does a Sankey with more than 10 items on one side. Larger diagrams name more items, and number panels stay a low strip. Each panel can override this, and any one panel can fill the window alone. On a portrait screen every panel shares pages. Pages change every 20 seconds. Uses a read-only token, which opens one dashboard and reads what a read-only account reads, and follows the chosen time range. A screen that opened with the period and the selection of its dashboard follows them when somebody changes them. What a person typed in the address of the screen stays |

**Refresh limit:** routers export active flows every 60 seconds under the recommended settings. Refreshing a panel faster adds database load without newer data, so 60 seconds is the default.

### Quality bar for the interface

- Built-in pages load in under 2 seconds at the 95th percentile, using summaries.
- Every chart shows data age, resolution and coverage.
- An application has the same color on all pages. Sites, routers and providers have none of their own: two neutral colors take turns, and their names tell them apart (D-60).
- Heatmaps run from blue for low volume through green and yellow to red for high volume. Cells show their value where it fits, numbers 1 to 5 mark the highest cells, and rows are ranked by volume. An operator can compare colors across the whole table or within each row. Light-cb and Dark-cb, the themes for color blindness, use a blue and yellow scale instead.
- Themes named Light, Dark, Light-cb and Dark-cb, keyboard navigation and dense tables are included from the start. The standard themes use the strongest colors for operators with full color vision.
- Test two pages with real operators before building the rest: Explore, which covers sites, routers and search, and the dashboard builder.

## 5. Background worker

`flo-worker` is a separate Go service for work that nobody should have to wait for. It shares the API’s code but runs on its own, so a slow import or report cannot slow down queries.

| Job | When | Build phase |
| --- | --- | --- |
| Import addresses, routers and sites from ranked sources ([addresses](addresses.md)) | Hourly and on demand | 1 |
| Refresh ASN and cloud address data | Daily | 2 |
| Mark coverage gaps and add substituted traffic | Every minute | 1 |
| Rebuild summaries after a role change | On demand | 1 |
| Count the traffic of the enterprise servers ([servers](servers.md#who-counts-and-when)), [Host pairs](host-pairs.md) and the outside of [VPNs and partners](vpn.md), in one pass over the new records | Every minute, and the stored days again after a change | Built |
| Run scheduled reports and evaluate alerts | On schedule | 4 |
| Archive closed days | Daily | 5 |

- **Jobs are safe to repeat.** Each is recorded in PostgreSQL with its state, so a restart resumes it and never runs it twice at once.
- **It does not publish settings directly.** Imports go through the same validation and versioning as a person’s change.
- **Failures are visible.** The page Data quality shows the last good run of every source. An admin sees the jobs under Admin, Jobs: first what waits or runs, what people asked for, and what failed and has not worked since. Routine work has one row for each kind, and a click shows its runs.

## Parts to reuse

Nothing from Akvorado itself is worth adopting. Its useful internals are separate libraries that flo can use directly under permissive licenses.

| Akvorado internal | Built on | Decision for flo |
| --- | --- | --- |
| Flow decoding | [GoFlow2](https://github.com/netsampler/goflow2), BSD | Use GoFlow2 directly |
| Fast ClickHouse inserts | [ch-go](https://github.com/ClickHouse/ch-go), Apache 2.0 | Use ch-go directly |
| Address-to-network lookup | [bart](https://github.com/gaissmai/bart), MIT | Use bart directly |
| SNMP polling | [gosnmp](https://github.com/gosnmp/gosnmp), BSD | Use gosnmp for daily interface discovery |
| UDP load balancer | Its own code, GPL | Skip. It rotates packets between sockets, which separates templates from data |
| Interface classification rules | Its own code, AGPL | Write flo’s own; the idea is common and the code is not needed |
| Web console and Kafka pipeline | Its own code, AGPL | Skip |

For the interface, use [SvelteKit](https://github.com/sveltejs/kit) (MIT), as vakr does. flo draws its charts itself, as SVG or HTML. Only the graph of relationships, and a scatter plot if one comes, load [ECharts](https://github.com/apache/echarts) (Apache 2.0) (D-46). vakr's custom pages show how to arrange panels without a grid library. Use [Bubble Tea](https://github.com/charmbracelet/bubbletea) (MIT) for the TUI.
