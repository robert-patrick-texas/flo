# Requirements and ideas from the first plan

The first draft plan for flo came before the design. This file keeps what is still useful
in it and what the design does not say yet. It also lists what was dropped, and why.

**Status: proposed,** except the sizes, which the maintainer accepted as the plan's figures
(D-21). [DECISIONS.md](../DECISIONS.md) wins where the two disagree. Phase numbers come
from the first plan and show only what builds on what. The pilot takes every requirement here, except the
filling-in of R-09.

## The questions flo must answer

Three questions come first: **What is using the network? What changed? Who and what is
affected?** Test each page, summary and stored field against this list. If it helps to
answer none of these questions, leave it out.

| Reader | Questions |
|---|---|
| Operations | Who and what uses the capacity of this site? What changed when this circuit filled up? Which sites talk to each other most? What crosses each data center? Which traffic uses the main circuit, and which the backup? Where do the two directions take different routes? By which gateway does each site reach the Internet? Does each VPN carry what comes out of it? |
| Architecture | How much traffic goes from site to site? How much crosses a data center with no need to? Which applications drive the size of circuits? Which sites would gain from their own Internet exit? What would a routing change affect? Which organization uses the network, and to reach what? |
| Security | Which hosts contact unusually many others? Which contact a network for the first time? Which send unusually much? Which applications use unexpected ports? |
| Leadership | Where does traffic grow? Which sites need a larger circuit? How much depends on each cloud provider? |

To answer for an organization, address ranges name one ([organizations](data-model.md#organizations)). To answer for the
main and the backup circuit, each circuit needs that mark.

## Requirements

### Collection

| ID | Requirement | Phase |
|---|---|---|
| R-01 | **Read sequence numbers by format.** NetFlow v9 counts [export packets](https://www.rfc-editor.org/rfc/rfc3954.html); IPFIX counts [data records](https://www.rfc-editor.org/rfc/rfc7011.html). Work out loss for each in its own way. A counter that starts again after a router restart is not loss. | 0 |
| R-02 | **Accept packets that arrive late or out of order.** Do not report them as lost or as copies. | 0 |
| R-03 | **An unknown field never stops decoding.** This includes vendor fields and fields of variable length. Report the number of each unknown field. | 0 |
| R-04 | **Record each template change,** with its time. It often means that someone changed the router. | 0 |
| R-05 | **Save and read capture files.** `flod` can write what it receives to a file with a size limit, off by default, and can read such a file back. This allows the comparison with nfdump, and repeats a fault. A capture holds real addresses, so it never enters the repository. | 0 |
| R-06 | **Publish one set of router export settings,** below, and report each router that differs. | 0 |
| R-07 | **Store the routing context (VRF)** when the router sends it. Where address ranges overlap, an address alone does not identify a host. | 1 |
| R-08 | **Count multicast once, on arrival,** however many interfaces it leaves by. | 1 |

Router settings to start from. Test them on each model before wide use:

| Setting | Value |
|---|---|
| Active timeout | 60 seconds |
| Inactive timeout | 15 seconds |
| Send templates again | Every 60 seconds |
| Sampling | Off |
| Metering | Arriving traffic only, on every routed interface, IPv4 and IPv6. Or both directions on the LANs only ([routers](../operations/routers.md#both-directions-on-the-lans)) |
| Sending address | A loopback address that does not change |
| Clock | Set by NTP |
| Port | UDP 2055 for NetFlow v9, UDP 4739 for IPFIX |
| Fields | Addresses, ports, protocol, input and output interface, start and end time, bytes, packets, TCP flags, DSCP, next hop, direction. Where available: application, routing context, AS number |

### Correct numbers

| ID | Requirement | Phase |
|---|---|---|
| R-09 | **Every total has a status:** complete, filled in from another router, or incomplete. Never show a filled-in or incomplete total as exact. | 1 |
| R-10 | **Allow for framing when comparing with interface counters.** The counters [include framing](https://www.rfc-editor.org/rfc/rfc2863.html); flow records count only the IP packet. The gap is larger with small packets. | 1 |
| R-11 | **Keep four times apart:** when the traffic passed, when the router sent the record, when flo received it, and when it could be searched. Each page shows the age of its newest data. With a 60-second active timeout, no page can be fresher than about a minute. | 1 |
| R-12 | **Store why a flow got its category:** the rule and the kind of evidence, such as a name from the router, a provider's address list, or a port. | 2 |
| R-13 | **Keep provider and application apart.** An address of a cloud provider does not say which application ran there. | 2 |

### Pages and charts

| ID | Requirement | Phase |
|---|---|---|
| R-14 | **Measures:** volume, rate, packets, packets per second, flows, and number of hosts contacted. One control switches between them. | 2 |
| R-15 | **Rankings of hosts:** most sent, most received, both together, most packets, most flows, contacts the most hosts, contacted by the most hosts, new, fastest growing, and sent against received. For conversations: largest and longest. | 2 |
| R-16 | **Compare any two periods:** the one before, the same hour yesterday or last week, chosen dates, and before and after a change. Rank by amount and by percent. A minimum volume keeps tiny changes out. | 2 |
| R-17 | **"Other" keeps the total true.** Each chart that shows only the largest items has an Other that a person can open. | 2 |
| R-18 | **A person chooses the columns of a Sankey diagram.** Ends: host, range, site, region, organization, AS number, provider. Middle: application, protocol, data center, carrier, router, interface, DSCP. | 2 |
| R-19 | **The interface page shows five figures side by side:** circuit rate, port speed, measured traffic, the part that flows explain, and the 95th percentile. It shows errors and lost packets from vakr, with a link to vakr. | 2 |
| R-20 | **Search by size and duration too,** such as more than 1 GB in the past hour. The search box suggests words. Nobody needs SQL. | 2 |
| R-21 | **A server view:** who uses this server, from which sites, what it depends on, and how much traffic an outage would affect. | 4 |
| R-22 | **An investigation can hold a ticket number.** | 4 |

First figures for the overview page: traffic now, volume today, active hosts, routers
reporting of routers expected, records lost, share classified, full circuits, and the
largest changes.

Heatmaps to offer: site to site, site by application, hour by weekday, circuit use over
time, provider by site, and record loss by router over time.

### Health, command line and operation

| ID | Requirement | Phase |
|---|---|---|
| R-23 | **Health also shows:** spool length, time to write to the database, time from arrival to searchable, days until flo begins to remove data early, and traffic from unknown ranges and unknown interfaces. | 1 |
| R-24 | **Commands also give JSON Lines,** one record a line, for long lists. | 1 |
| R-25 | **flo reports nothing to the outside about itself or its use.** It works with no Internet connection. | 1 |
| R-26 | **Retention has a setting for each kind of data:** flow records, summaries by the minute, summaries by the hour, range pairs by the hour, and health (D-56). Keep about 30% of the disk free. | 1 |
| R-27 | **Test the restore.** Settings and roles come back from a backup, and a spool that is read again counts nothing twice. | 1 |

## Targets for acceptance

| Subject | Target |
|---|---|
| Steady load | Twice the measured peak for 24 hours. Until the peak is known: 100,000 records a second |
| Burst | 250,000 records a second for 15 minutes |
| Loss | None that is unexplained, in a controlled test |
| Copies of export packets | Every copy that the test adds is removed |
| Totals | Exact for test flows with a known answer |
| Fresh data | 95% of records can be searched within 10 seconds of arrival |
| Built-in pages | 95% load in under 2 seconds |
| Long ranges, from summaries | 95% load in under 5 seconds |
| IPv6 | Does everything that IPv4 does |
| Database outage | No loss while the spool has space |
| Size | 500 routers, 250 sites, and 25 people at once. Plan figures, not measured needs. Early versions run with fewer |

## Test flows with a known answer

A good-looking page can hide wrong totals. So the flow generator must know the true total
of each run, and the test compares it with what flo reports. The generator covers:

- several routers that report the same traffic, with different start times and timeouts
- transfers that last longer than the active timeout
- copied, missing, late and out-of-order export packets
- router restarts and template changes
- address translation, load balancing over several paths, and different routes each way
- tunnels, where the inner and the outer traffic are both reported
- ranges that overlap, multicast, and IPv6
- a sampled router, which flo must report as an error
- a tunnel over the Internet, a site with a line of its own to the Internet, two Internet edge
  routers in a row, and a site without a router
- a database outage, and a switch to a backup collector

## Where the data model started

[data-model.md](data-model.md) replaces this section. It stays as the list to check that
page against.

Fields of one stored record:

| Group | Fields |
|---|---|
| Origin | router, observation domain, collector, batch |
| Time | start, end, sent by the router, received |
| Ends | source and destination: address, port, matched range, site, scope, class, AS number |
| Network | IP version, protocol, TCP flags, DSCP, routing context, next hop |
| Amount | bytes, packets |
| Interfaces | input, output, and the role of each |
| Meaning | category and why, tags, who started it |
| Counting | counted, filled in |
| Versions | record layout, address table, rules |

Summaries to weigh, each narrow:

| Summary | Step |
|---|---|
| Interface | 1 minute |
| Site | 1 minute |
| Application | 1 minute |
| Site and application | 5 minutes |
| Site pair | 5 minutes |
| AS number or provider | 5 minutes |
| Router health | 1 minute |
| Host | 5 minutes. This one can grow almost as large as the detail: measure it first |
| Range pair and application | 5 minutes. Not in the first plan. Groups and labels are built from ranges, so filters on them could use it: measure it first |

## Ideas for later

- **Baselines:** start with plain statistics, such as the median for this hour and weekday.
  Look for missing traffic too, not only for more of it. A minimum volume prevents noise.
- **Capacity:** use in business hours, how long a circuit stayed full, growth each month,
  and when it will be full. Show the assumptions behind each forecast.
- **Path:** traffic seen at each router, and the moment when a route changed.
- **Tunnel overhead:** how much of a circuit goes to encryption and tunnel headers.
- **More sources:** flow logs of cloud providers, country of an address, a check of route
  origins, and a service desk for the owner of an application.
- **Links between the tools.** One fault, followed through all of them: sunstone shows a
  slow site; vakr shows a full circuit; flo names the cause; hirdir names the owner; karvi
  runs the commands; segl shows the other routes.

## Dropped, and why

| The first plan said | Now |
|---|---|
| Three stored sets: observations, logical flows, conversations | One set, with a mark on each counted record. The two directions join when a query runs |
| Count where traffic leaves a site, and at the Internet edge | Count where traffic enters the network. The Internet edge sees translated addresses |
| Match flows across routers to remove copies | Matching only traces a path or fills a gap |
| NetFlow v5 and sFlow; support for sampling | NetFlow v9 and IPFIX (proposed). A sampled router is an error |
| Kafka, Rust, SQLite, D3 | A spool on disk, Go, PostgreSQL, one chart library |
| Seven servers | One, then a second as a backup |
| Six roles, added in a later phase | Three roles and local accounts from the first release. Single sign-on comes later |
| Refresh every 5 to 30 seconds | Every 60 seconds, because routers send no faster |
| Replay with a play button | A time slider and zoom. The maintainer asked for this change |
| Detail kept 14 days | 10, 15 or 30 days |
| A choice between "as observed" and "current" labels | Fixed for each kind: groups and labels are current; categories, tags and sites are as observed |
| Evaluate Akvorado as a base | Done: not used. flo uses open libraries directly |
