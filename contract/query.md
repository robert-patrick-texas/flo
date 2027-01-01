# Asking about flows

Every chart, table and command sends one `Query` to `POST /api/v1/query` and gets one `Answer`
([`openapi/query.yaml`](openapi/query.yaml)). This page says what the words mean. The code that
answers is `internal/query`.

## Which flows

- **`view: counted`** reads the records that count (`mark` 1). Totals of the enterprise come from here only.
- **`view: interface`** reads every record that the chosen routers or interfaces sent, counted or not, but *extra*
  ones. It needs a term for `router`, `interface`, `circuit`, `carrier` or `role`.
- **`view: outside`** reads the records seen outside the firewall (`mark` 3). Addresses are translated there.

An answer never mixes two views. The records and conversations behind a chart are asked with the view of the chart.

**A page or a command that asks for `counted` asks for `interface` as soon as the selection names a router, an interface, a
circuit, a carrier or a role.** The router that counted the inbound traffic of a site stands in a data center, so the router of the site
would show almost none. A panel with `counted` is asked in the same way. `model.ViewFor` and `web/src/lib/api/view.ts` hold
this rule, and nobody writes it a third time. It looks at the terms that `POST /search/parse` gave, too.

## Near, far, in and out

Each flow has a **near** end, the one that the selection is about, and a **far** end. **Out** means that the
source is near. **In** means that the destination is near.

| Selection | Near end |
|---|---|
| Names a site, region or kind of site without an end | The end in that place |
| Else names a host or address, else a server, else a label, else an organization, else a range | The end that matches |
| Names `near.` or `far.` | As it says |
| Nothing | The end with the higher rank: field site, then data center or gateway, then an enterprise address with no known site, then outside, then none (multicast) |

- **Both ends match a term without an end, or both have the same rank:** the flow shows once, as **out** of its sender. Where
  `near.` and `far.` fit both ways, the end with the higher rank is near, and the source when the ranks are equal.
- So with nothing selected, every counted flow has a direction, and in and out add up to the true total. Only the number of
  `hosts` looks from both ends: see Numbers.
- **A row of a ranking can be lower than the page of the same thing.** Traffic from S01 to S02 stands in the row of S01 only.
  Select S02, and it is there too, as in. So by what came in, a data center stands low. The rankings say so where nothing is selected.
  A list of hosts, of sites or of servers asks with `both_ends` instead: see below.
- **Beside a term for a site or a region, `site` and `near.site` differ.** With the region West, `site:S02` and `far.site:S02` also
  match the traffic from S01 to S02. For the traffic inside S02 alone, ask for `near.site:S02` and `far.site:S02`.
- **In a ranking by `conversation`** the left end of the row is near where both could be, as in the search `a <-> b`. So both
  directions show. In and out of `total` then differ from those of the same question without it, and their sum does not.
- The other kinds of terms then only narrow: a label beside a site keeps the flows with that label at either end.
- **`group` alone describes the far end,** in a term and in `group_by`. It never chooses which end that is: traffic from S01 to
  the Internet is not in the group of the enterprise. So a row of a ranking by group and the page of that group are the same
  traffic. `near.group` is there for "group to group".
- **For `view: interface`,** in is what arrives on the chosen interfaces, and out is what leaves by them. A
  router stands for its interfaces with the roles `wan` and `firewall`; without any, for those with `outside`; then
  `router`. So traffic between two routers of one site is not counted twice, and a line to the Internet at the site is there.
  A tunnel is there as its outer packets, which fill the line. Choose the interface of the tunnel (role `tunnel`) to see what is
  inside. Where a router measures every line and the tunnel [on its LANs](../docs/operations/routers.md#both-directions-on-the-lans), no record has the
  outer packets: there the tunnel stands beside the line. Several routers in a row are
  joined from the records: each direction of a conversation once, from the router that saw the most of it. Only in and out follow
  the interface: near and far follow the table above. In a ranking of ends by the number of `hosts`, in and out are those of the end,
  and not of the interface: see Numbers.

**Lists of hosts, of sites and of servers: `both_ends`** (D-77). A person who reads "Busiest hosts" expects each one with all of its own traffic. So `/query`
takes `both_ends` for the kind `ranking` with `near.host`, `near.site` or `near.server` alone in `group_by`. Any other question with it is refused with 422. The
rule holds where nothing in the selection says which end is near, by the table above:

- **A flow stands in the row of each of its ends,** as out of its source and as in to its destination. In and out are those of the host, the site or the
  server, in the view `interface` too. Traffic inside one site, or between two addresses of one server, counts once for it, as out.
- **Only ends in the enterprise have a row.** The Internet and multicast have none. "Site not known" has one. In a list of servers, what has no server has no
  row: it is in `total` alone.
- It holds for every measure, for `trend`, and for the other period of `compare`.
- **`both_ends` in the answer is true then.** Where the selection does say which end is near, the rows are the same as without it, and the answer says
  false.
- So the row of a host, a site or a server is the number on its own page. Parts of a whole do not ask in this way: shares, stacked series, a Sankey, a heatmap and
  what changed.

## The selection

`selection` is a list of terms. **Values of one term widen it. Several terms narrow it.** Each chip on a page is one
term. `search` holds typed text, and means the same as the terms that `POST /search/parse` makes of it.

## Fields

*Ends* means that the field belongs to an end: `near.site`, `far.site`, `src.site`, `dst.site`. Without an end it
means either one in a term, and the near one in `group_by`. *Records* means that no summary has the field: the answer
comes from the flow records, and reaches back only as far as they are kept. *Partly* means that this is so in every view but
`interface`.

| Field | Value | Ends | Records | Meaning |
|---|---|---|---|---|
| `site` | ID | yes | | Site as it was when the flow arrived. 1 is outside, 2 not known, 3 none |
| `region` | ID | yes | | Region of the site now |
| `site_kind` | `field`, `data-center`, `gateway`, `outside`, `none` | yes | | Empty: the site is not known |
| `label` | ID | yes | | Label of the range now. 0: none |
| `organization` | ID | yes | | Organization of the range now. A term includes its children. 0: none |
| `range` | Number | yes | | The smallest known range, or a provider's list |
| `scope` | `private`, `internet` and so on | yes | | As it was when the flow arrived |
| `class` | `extranet`, `threat` and so on | yes | | As it was when the flow arrived. In a term: has it. In `group_by`: the first that matches |
| `provider` | Number | yes | | A published address list. 0: none. A known range that lies whole inside a list is in the list too. When a list holds only a part of a known range, the flows of that part do not show in the list |
| `group` | ID | yes | | Traffic group. Alone: of the far end. In `group_by` each flow is in one: the first by the order of the groups, or 0, not grouped |
| `as` | AS number | yes | | Of an outside address |
| `host` | Address | yes | yes | One address. `host_5m` answers for enterprise hosts at the near end |
| `address` | Address, prefix or host name | yes | yes | Only in a term. A prefix that is a known range needs no records |
| `server` | ID | yes | | The enterprise server of the address, by the entries of now. 0 in an answer: none. A term cannot select that. In `group_by` it goes only with the time, `site`, `app` and `initiator`: see [Servers](#servers) |
| `port` | Number | yes | yes | |
| `app` | ID | | | Application category. 1 is Unclassified |
| `tag` | ID | | yes | A flow can have several, so rows can add up to more than the total |
| `initiator` | `near`, `far`, `unknown` | | | Who started the conversation |
| `protocol` | Number | | yes | |
| `service` | `tcp/443` | | yes | Protocol and port of the side that did not start it |
| `dscp` | Number | | partly | |
| `router_app` | Text | | yes | Application that the router named |
| `vrf` | Number | | yes | |
| `router` | ID | | partly | In `counted`: the router that counted it |
| `interface` | ID | | partly | An interface keeps its ID when its index changes |
| `role` | `wan`, `hosts` and so on | | partly | Of the interface |
| `circuit` | ID | | partly | Its interface |
| `carrier` | Text | | partly | Of the circuit |
| `data_center` | Site ID | | yes | Only in `group_by`, beside `near.site`: the data center on the way. See below |
| `gateway` | Site ID | | yes | Only in `group_by`, alone or beside `near.site`: the site whose firewall the traffic passed. 0: not seen. See below |
| `conversation` | Two addresses | | yes | Only in `group_by` |
| `hour` | 0 to 23 | | | In the time zone of flo |
| `weekday` | 1 to 7, Monday first | | | |
| `bytes`, `packets`, `seconds` | Number | | yes | Only in a term, with `over` or `under`, and only for conversations and records. See below |

`internal/model/fields.go` has the same list for programs. A test keeps the two equal. `model.Viewer.Check` holds a question
against the rules of this page.

**The data center on the way.** A counted record of S01 does not say which hub it crossed. So `data_center` asks the hubs
themselves, in `view: interface`: records that arrive on an interface with the role `wan` at a router of a data center or gateway
are out of their source's site, and those that leave by one are in to their destination's. So are those by an interface with the role
`tunnel`: what is inside a tunnel says whose traffic it is. Its outer packets, which end at that router, stand in no row. The site of that router is the data
center. It needs no term for a router. Traffic that crosses two data centers stands in both rows, so `total` is the sum of the
rows and not the total of the enterprise. A question of the kind `total` with it is refused with 422. The lines of the map and the middle of a Sankey ask in this way. **The picker "data
center" is another thing:** it makes the term `far.site`.

**The gateway.** `gateway` says by which firewall traffic with outside left and came back, in `view: counted`. A site with a line of its own is a
gateway too. Each direction goes by its own way:

- **Out is where it left.** A stored record of the same traffic leaves by an interface with the role `firewall`: the site of that router is the gateway. The
  record that counts was made where the traffic entered, so flo asks the kept records too. A packet that passes two firewalls counts for the first one that it
  leaves by.
- **In is where it came in:** the site of the router that counts it on an interface with the role `firewall`.
- **The rows add up to the total,** out and in each by itself, to the byte. What no router at a firewall saw, and what its record does not say, is in the row 0,
  "Not seen". So is all traffic that stays inside.
- The role is that of the interface at the time when the router sent the record, as for the mark.
- **`seen_as` in the key** has the addresses that the outside sees for this gateway, five at most, those with the most traffic first. They come from the
  records outside the firewall. It is missing where no router outside the firewall sent any.
- Beside `gateway`, `group_by` has `near.site` or nothing. All else is refused with 422. The selection can have every field but those of an interface.

**A size or a duration belongs to a whole conversation** in the period: in `POST /conversations`, and in `/query` grouped by
`conversation`. A router sends a record each minute, so a copy of 5 GB is ten records, and none of them is over 1 GB. In
`POST /flows` it tests one record. Any other question with it is refused with 422: `/query` takes it only for the kind `ranking`,
grouped by `conversation` alone.

## Which table

The query layer chooses, and `info.resolution` says what it read. The first one of the view that holds every field wins:

| Table | View | Holds |
|---|---|---|
| `site_pair` | `counted` | site, region, kind of site, app, initiator |
| `outside` | `outside` (mark 3) | site, region and kind of site of the enterprise end, app, provider, AS number. Not who started it |
| `outside` | `counted` (mark 1) | the same. Only where a term holds the question to traffic with an end of scope `internet` |
| `range_pair` | `counted` | site, region, kind of site, app, initiator, range, label, organization, group, provider, scope, class |
| `host_5m` | `counted` | host as a near end, with site. Only without an application, and not beside a site, region or kind of site without an end. A host whose range is newer than the period comes from the records up to then |
| `server` | `counted` | server, with site, region, kind of site, app, initiator. Only where a term or `group_by` names a server |
| `host_pair` | `counted` | host at both ends, address, site, region, kind of site, app, initiator, range, label, organization, group, provider, scope, class, AS number. Whole hours only, and bytes, and how many hosts met. **A page reads it only when its answer is the same as from the records:** see [Host pairs](#host-pairs) |
| `interface` | `interface` | router, interface, role, circuit, carrier, app, dscp |
| `flow` | all | everything |

**Traffic between two outside addresses** has the provider and the AS number of its destination only in `outside`. So a question
about the provider, the AS number or the group of another end than the far one first looks whether there is such traffic in the
period. If there is, `range_pair` or the records answer, also when they reach back less far.

**`outside` knows the numbers of published lists only.** A known range that lies whole inside a list keeps its own number, and stands
there under no list. While there is such a range, a question about lists is answered from `range_pair`, or in the view
`outside` from the records, which reach back less far.

**`host_5m` has two rows for a flow between two enterprise hosts.** The query layer keeps the one of the near end: with nothing
selected, the row whose `site` has a higher rank than its `far_site`, and for the same rank the one with direction out. With
sites selected, the row whose `site` is one of them, and when `far_site` is one too, only direction out. `total` comes from
`site_pair`. What has no enterprise host at its near end is in `rest`.

**`server` has two rows for a flow between two servers,** one for each end, and none for a flow without one. Each row names the server and the site of both ends, so
the query layer keeps one of the two and then finds the near end as in `site_pair`. [`0505_servers.sql`](clickhouse/0505_servers.sql) says which one it keeps. In
`group_by` without `both_ends`, the row "no server" (0) is the total of `site_pair` less the rows of the servers.

A period that does not begin or end at a step of its table takes its ends from a finer table that is still kept. When
there is none, flo reads whole steps, and `info.from` and `info.to` say which period it read. So a total is never of
another period than the one it names. From `flow`, a total takes the part of each record that is inside the period, by the
rule of [the data model](../docs/design/data-model.md#bytes-are-spread-over-time), so it reads from one hour before the period
on. Then it equals the total of `site_pair` to the byte.

**A period that ends now ends two minutes ago** (`model.Settled`): routers report a long transfer once a minute, so the newest
two minutes are never full. `info.to` says so. Lists of records and conversations go up to now. How complete the newest two
minutes are is not known yet: `coverage` leaves them out, and a list of them alone is `incomplete` without a share.

**An hour in which the index of an interface changed** is read from the minutes: `interface_1h` has the index, and one index then
stood for two interfaces. When the minutes are gone, a note says that the hour mixes two interfaces.

**A part of the records or of a summary can go early,** because of a limit of the disk, or because a person asked for it. The table
`removed_part` names each one, and `until` is the first moment after it: days of records and of the summaries by minutes, and months of
those by the hour. A few late records can fill a piece of such a part again, so flo reads each table only from the end of its last removed
part on. Another table answers for the time before, or a note says that it is gone. For Host pairs and the tunnels, a row can also say from
when on they were counted: then nothing went ([why](README.md#tables)).

**The first hour of the oldest day of records is not whole.** A record is stored in the day in which it begins, and lasts up to an
hour. When a day goes, so do the parts of its records that belong to the next day. So flo reads records from one hour after the
start of the oldest day on.

For a period up to 3 days the steps are the finest ones of the table: minutes for `site_pair` and `interface`, 5 minutes for
the others. Beyond that they are hours, or the next ones that are still kept.

### Servers

An enterprise server is a name for addresses and ports. **Each end of a flow belongs to one at most:** the smallest range that holds the address wins, and in it
the entry with the port. `internal/servers` has the rule, and nobody writes it a second time. The port is that of the server's own end.

- **`flo-worker` counts by server, 1 to 2 minutes after the flows are stored** (`server_5m`, `server_1h`). `server_counted` says how far it is.
- **A term `server` alone is up to date:** flo takes the newest batches from the flow records, by the addresses of the server
  (`Table.Pieces`). [`0505_servers.sql`](clickhouse/0505_servers.sql) says how the two join, so that no flow counts twice and none is missing.
- **A question that groups by server ends at the last whole 5 minutes that are counted,** and `info.to` says so. So does one that only leaves a server out. What a
  router sends late stands under "no server" until it is counted, a minute or two.
- **A term `server` goes with every field and every view.** Where the table does not have the other fields, the flow records answer, as far back as they are kept. In
  the view `outside` a server has only its addresses that pass without NAT.
- **In `group_by`, `server` stands once, in the view `counted`,** and beside it only `site`, `app`, `initiator`, `hour` and `weekday`. The selection
  may then have these, `server`, `region` and `site_kind`. The measure `hosts` does not go with it. All else is refused with 422.
- **What is not counted is never zero.** The traffic of a server is known from its `counted_since` on: `info.from` says so, and a note gives the reason. Where
  the question has several servers, it begins with the one that was counted first, and a note names the others with their moments. In the row of a server that is
  counted later than the period begins, an amount or a point of 0 from before that is null. Both amounts of the other period are null when the counting began after
  the start of that period. When nothing is counted yet, a question for some servers is answered from the flow records, as far back as they are kept, and one that
  groups by server is refused in words.
- **The days that still have flow records follow the servers of now.** After a change flo counts them again. Older time stays as it was counted.

### Host pairs

`host_pair_1h` has one row for each hour, client, server and application, and is kept longer than the flow records (`retention.pair_days`). The client is the host that
began. [`0506_pairs.sql`](clickhouse/0506_pairs.sql) says what each column means.

- **A page reads it only when its answer is the same as from the flow records,** to the byte and to the host. Those that can are the ranking of hosts by the hosts
  that they met, Hosts that contact many others, the clients and destinations of Top talkers, the graph of hosts, New destinations, the list of host pairs, and what
  two hosts sent each other by the hour. A test asks each of them both ways. Internet and cloud has nothing to gain: its sites with a line come from the summaries,
  and the rest of it needs ports or the records outside.
- **Most of these pages read it only for a period that begins before the flow records do.** Later it is no faster. This holds for the graph, the list, Top talkers,
  two hosts by the hour, and the time before in New destinations. Hosts that contact many others reads it for its usual values alone, by the same rule. The ranking
  of hosts by the hosts that they met reads it always.
- **It has no ports, services, DSCP, tags, routers or interfaces, and nothing of the outside view.** A question with one of these goes to the flow records. So does the
  part of an answer that needs one, such as the number of ports beside a host.
- **It has whole hours.** The parts of an hour at both ends of a period, and the newest batches, come from the flow records, by the same rule as for the servers.
  `counted` says how far it is.
- **"Met" is `sent_records` or `received_records` above 0,** and never an amount of bytes above 0: a small part of a long record can be 0 bytes.
- **It has no time inside an hour.** What needs one comes from the flow records, such as points shorter than an hour. So does an hour of the day in a time zone that is
  half an hour off.
- **It has no single record.** New destinations shows the address of the largest record in a network, and the first moment. So it reads the period from the flow records, and
  only the time before it from the table.
- **It has no packets and no number of flows.** `sent_records` says that there was one, and is no such number.
- **Further back than the flow records it is alone.** `info` then says so, and what needs ports says that it is no longer kept.
- **What is not counted is never zero.** Before the first count, behind it, and while a day is made again, the flow records answer, or the answer is incomplete and
  says why. With `retention.pair_days` at 0 there is no such table for a question, and each page works from the flow records.

### Range numbers

A stored flow carries the number of the range that was the smallest one on arrival. So the numbers of a range are its own; those
of all ranges inside it; and those of ended ranges (`ended` in the settings) whose prefix is inside it.

A flow from before `since` carries the number of the range around it, or of the next one around that, until one whose
`since` is before the flow. For that part of the period the answer comes from the records, by address. When they are gone it
comes from the range around it, and a note says so.

## Numbers

- `rows` and `rest` add up to `total`, but for `tag`, for `hosts`, because different hosts cannot be added, with `both_ends`, and for a rate by
  `hour` or `weekday`. An export says how much is in no row of its file.
- **With `both_ends` in the answer, `rows` and `rest` add up to more than `total`:** what two hosts or two sites exchange is in the rows of both. `total` counts
  each flow once, as always. In a list of servers they can also add up to less, because the traffic without a server is in `total` alone. `rest` is the sum of
  the other rows by the same rule, and never `total` less the rows. Every page and command that shows such a list says so.
- **Two periods compare over the same length.** Where one of them has only whole hours or minutes left, both are cut to the whole
  steps in them, and a note says so. Where that is not possible, the answer is incomplete. A rate compares anyhow.
- A rate of in is over `info.seconds_in`, and one of out over `info.seconds_out`: the minutes whose coverage in that direction is
  above 0, and those without coverage in which traffic is stored all the same, such as a long transfer that came after a silence.
  Its bytes are in the rate, so its time is too. The view `outside`, and a time whose minutes are gone, have the first kind only. So a gap in all that the question reads never lowers a rate. A gap in a part of it does: when one site is silent, its
  row in a ranking of several sites is too low, and when one of two routers that count the traffic from the Internet is silent,
  that rate is too low. The answer is incomplete then. A rate of both is the sum of the two rates.
- **A rate by `hour` or `weekday`** is over the minutes of that hour of the day or that day of the week, and `total` is over the
  whole period. The rows are ranked by that rate. When the limit cuts rows off, `rest` is null. Their points have no rate: a series or a trend is refused with 422.
- A point is null when the coverage in that direction is 0 for all of it. `covered` gives the coverage of each point. In it, a minute without any row counts as 0, as it
  does in `share`. A point of `trend` is in and out together, so it is null when one of the two is not known.
- **A field site with a line of its own to the Internet:** a point of in is null too when the router of that line was silent for all
  of it. `silent` and a note name that router. The rate of the whole period is too low then, and the answer is incomplete.
- `hosts` counts the different hosts at the other end of each row. **While nothing in the selection says which end is near, a flow
  stands at both of its ends in the enterprise:** as out of its source, and as in to its destination. So a server of a data
  center that sends to every field site has a row with all of their hosts, and what came in is whole too. A host outside has a
  row only when the selection asks for it, with `near.site:1`. An address of the firewall for NAT is no host: the server behind it has a
  row, and the address has one only when the selection names it with `host`. With `group_by: ["near.host"]` and `limit: 1`,
  `rest.count` plus 1 is the number of active hosts of the enterprise.
- **`hosts` in the view `interface`:** where each row is an end, such as `near.host`, the rows are as above: out is the number of hosts
  that it sent to by the chosen interfaces, and in of those that sent to it. Any other row, and a total, counts the far ends of what came
  in by the interface, and of what went out.
- `change` is by the amount of in and out together against the other period, up or down. `grew` is by growth only. A row that
  had nothing before is new. `change_percent` goes by how many times larger or smaller a row is now: a fall to a tenth stands
  beside a growth to ten times. What is new, and what is gone, comes first, the largest of it at the top. It leaves out rows that
  were below `minimum` in both periods.
- **`before` says of the other period what `info` says of the first.** When either one is
  incomplete, a page says beside the change how much is covered. It calls the change not sure when less than 99% is covered, when more than
  1% of the records was lost, or when the share is not known (D-61). A row for a site that had a gap says so.
- **Questions over a limit wait in line,** up to `query.timeout`. A page sends all of its questions at once, and never tries
  again by itself. Only when 50 of one account wait does it get 429.
- **What several panels or people ask at the same time, flo reads once,** and it gives that answer again for a minute at most. Not when
  the flow database changed: before each question flo reads what the tables are made of, and any new row, correction, rebuild or
  removal that can touch the period ends the answer. So this never shows an older number, or calls something complete that is not.

## Coverage

**For `counted`** it comes from `coverage_1m`. The question reads these rows, and each row and minute weighs the same in `share`:

| Direction | Rows |
|---|---|
| Out | `out` of the near sites |
| In, when a term names far sites | `out` of those sites: it is counted where it enters |
| In, else | `in` of the near sites. For a field site with a line of its own to the Internet, the row has the routers of that line too. When a data center or gateway is selected: also `out` of every field site, because those send to it |

The `out` row of a site behind the firewall of another one (D-64) stands for the routers there with an interface of the role `firewall`: only they count what it
sends. A silence names the router with its own site. In this table such a site is a field site, whatever its kind: its `out` row is read like theirs, and its
routers count nothing for others.

- **The near sites** come from any term: the site itself, those of the region, the site of the range of a host, or the sites of all
  ranges of a label or an organization. With nothing selected they are all sites that have a row.
- **A row with `expected` 0** is a site that sends and that no router counts, such as one that is not connected yet. Notes give the
  number of such sites and name the first few. One that has a router for a part of the period has a gap for the rest.
- **`complete` means that nothing is known to be missing:** each share is exactly 1, no router that the rows stand for was silent,
  and, for traffic in without far sites, no field site has an `out` row below 1. A note names such a site ("What S77 sent from 10:10 to
  10:20 is missing"), and the share of the traffic in is multiplied by the mean of the `out` rows of the other field sites: that much of
  what can come from them was measured. So ten minutes of one site among forty hardly move it, and half of the sites silent for a day
  do. `covered` of a point leaves this out. A small gap in a long period shows as incomplete with a share near 1, and the page shows both.
- **Loss counts.** One lost record in a million is incomplete too, and `lost` says how little it is.

- **A minute without a row** counts as 0 in `share`. A note says why: it is before the first record of flo; no collector ran, or
  what it measured still waits in its spool; or a collector ran, and flo had no router yet that measures this traffic.
- **A router with an active timeout over a minute** reports a long transfer late. A period that ends less than that time ago is
  incomplete, and a note names the router.
- **The time before a gap lacks a part too.** A router reports a long transfer once in each active timeout, and one that ended just
  before that only after the inactive timeout. When a silence, a loss or a stop of the collector takes that report, the bytes before the
  gap are missing. So a period is incomplete when it has a part of the two timeouts together before a gap of a router, also when the gap
  comes after the period. A note names the first such time. In `share` and `covered` it counts as half, for that router and for the part
  of the records that the gap took. Half is the mean when all traffic is long: flo cannot know how much of it was. A timeout that flo does
  not know, or that is shorter, counts as 60 seconds for the active and 15 for the inactive one. A router that names the start of
  the whole flow in each record, as Juniper does, reports with the next full minute after the timeout: for it a minute comes to that.
- **A correction that is not finished** makes each answer about its time incomplete, and a note gives the time. The records of a day are
  corrected first, and its totals after them. A rebuild that fails between the two leaves its row in the table `half_day`, until a rebuild
  of that day ends well.
- **`silent` gives the true beginning of a silence,** also when it is before the period, up to 31 days back.

**For `interface` and `outside`** it comes from `router_1m`, by `model.RouterCoverage`, for the routers that the question reads.

**A line of a field site that its router did not measure** gives a note with the time: what the site got from the Internet is missing, and not only what it sent. **A LAN of which a router
reports nothing that leaves by it,** where the settings ask for that, gives a note with its name, and the coverage stays. The collector says that of now: a time before it began has no such note, and
none is left when the monitor is there.

**Two routers with `hosts` at one site, and an interface without an address,** give a note: traffic between them can count
twice.

## The search box

Words are joined by "and". Upper and lower case are the same.

| Type | Means |
|---|---|
| `192.0.2.77`, `192.0.2.0/24`, `2001:db8:42::/48` | That address or range, at either end |
| `s01-ws-149` | A site, a router or a host with exactly this name. Then a label, application, region, group, organization, provider, circuit, tag or server with this name. Then the hosts whose names begin with the word |
| `S01 backup` | The one thing with exactly this name of several words, such as a circuit. Without one, each word by itself |
| `S01`, `site:S01`, `site:S01,S02` | A site, or one of two |
| `far.site:DC1` | The far end is there |
| `region:west` `router:s01-wan-r01` `interface:s01-wan-r01:Te0/0/0` `circuit:"S01 main"` | By name. Quotes hold a name with spaces. Two quote signs inside quotes are one that belongs to the name |
| `server:payroll` | An enterprise server, by its slug. `far.server:payroll` for the far end |
| `label:contractors` `org:ops-field` `group:internet-business` `app:voice-and-video` `tag:teams-unmarked` `provider:microsoft-365` | By slug: small letters, and a dash for all else |
| `port 445`, `port:445`, `tcp/443`, `udp`, `dscp:46`, `dscp:EF`, `as:64500` | |
| `threat`, `watched`, `extranet`, `internal`, `internet` | A class. The first two need an operator |
| `started:here`, `started:there` | Who started it, seen from the near end |
| `>1GB`, `<10KB`, `>1h`, `<5s`, `> 1 GB` | Size or duration of a conversation. 1 GB is 1,000,000,000 bytes |
| `-app:backup`, `-S01` | Not |
| `192.0.2.111 <-> 198.51.100.14` | Only traffic between the two. The left one is the near end |

A prefix of IPv6 never holds IPv4 traffic: `::/0` is all of IPv6.

A suggestion has `start`: the place in the typed text from which on it takes the place of the text. A name can have several words.

A thing that is disabled is not found by its name. A query that still names it by its ID, such as a panel of a
dashboard, is refused with 422 and the code `disabled`: the page says so, and never shows a zero.

A word that means nothing is a mistake with its place in the text. It is never left out without a word.
