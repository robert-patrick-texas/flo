# Decisions

What was decided about flo, and when. The open questions come last.

## Decided

| ID | Decision | Date |
|---|---|---|
| D-01 | **flo is written in Go,** for fast performance. | 2026-12-20 |
| D-02 | **The license is the Apache License 2.0.** | 2026-12-20 |
| D-03 | **flo works with hirdir, vakr, sunstone and karvi.** It covers the functions that those tools don't. | 2026-12-20 |
| D-04 | **Each flow counts once, where it enters the monitored network.** The role of the input interface decides it, one record at a time. Every record is kept. ([counting](design/counting.md)) | 2026-12-25 |
| D-05 | **No sampling, and no firewall NAT logs.** Traffic seen outside the NAT is a separate view and never adds to inside totals. | 2026-12-25 |
| D-06 | **Five parts:** `flod` (collector), `flo` (CLI and TUI), `flo-api`, the web interface and `flo-worker`. ([components](design/components.md)) | 2026-12-25 |
| D-07 | **ClickHouse holds flows and PostgreSQL holds settings.** Akvorado is not used; GoFlow2, ch-go, bart and gosnmp are. | 2026-12-25 |
| D-08 | **Sources are ranked, and CSV is always first.** The smallest range wins, unless a CSV row is marked `overrule`. ([addresses](design/addresses.md)) | 2026-12-25 |
| D-09 | **Detail is kept 10, 15 or 30 days.** Summaries are kept longer. Export to a long-term archive comes later. | 2026-12-25 |
| D-10 | **Traffic groups apply when a query runs. Application categories and tags are written on arrival.** Only an admin, on the command line, can change them on stored flows. | 2026-12-25 |
| D-11 | **Three roles.** Operators and admins create, change, disable and enable shared objects. Only admins delete, and only admins see the Admin page. | 2026-12-26 |
| D-12 | **Only registered routers' flows are kept.** Others wait in a list for an admin to accept or ignore. | 2026-12-26 |
| D-13 | **flo is a standalone app.** hirdir supplies places and routers when present, and vakr supplies interfaces for the routers it polls. flo runs without either. ([integrations](design/integrations.md)) | 2026-12-26 |
| D-14 | **One time zone for every page,** `America/New_York` by default. Storage, the API and exported files use UTC. | 2026-12-26 |
| D-15 | **One VM first (pattern A), then a primary and a backup (pattern B).** Pattern A includes what B needs. The voting VM and pattern C stay on the roadmap. ([resilience](design/resilience.md)) | 2026-12-26 |
| D-16 | **flo follows vakr for its common features:** one signed `.deb`, `self-update` with rollback, `config`, `setup`, `doctor`, `check health`, local accounts and display tokens. ([operations](design/operations.md)) | 2026-12-26 |
| D-17 | **Database fixes install through unattended upgrades.** PostgreSQL is pinned to its major version, and ClickHouse to one long-term release. | 2026-12-26 |
| D-18 | **PostgreSQL 19, from PostgreSQL's own apt repository.** | 2026-12-26 |
| D-19 | **Development targets a physical host or VM.** An Incus container, also one inside a VM, is covered by an administrator guide with provisioning scripts. Testing the guide is optional, for some major releases. | 2026-12-26 |
| D-20 | **Anycast is optional and off by default.** | 2026-12-26 |
| D-21 | **The plan's sizes are 500 routers, 250 sites and 25 people at once.** They are figures to build and test for, not measured needs. Early versions run with fewer. | 2026-12-26 |
| D-22 | **Organizations come from a CSV import, and admins can also enter them in the web interface.** ([data model](design/data-model.md#organizations)) | 2026-12-26 |
| D-23 | **The first release is a pilot:** collector, command line and web interface on one server, used in a real network early. What it teaches shapes the next versions. ([pilot](PILOT.md)) | 2026-12-26 |
| D-24 | **flo follows vakr's approach in most things,** beyond the features of D-16. | 2026-12-26 |
| D-25 | **The pilot goes wide.** It has as much of the core functionality as possible, and not the least that works. Reviews by several reviewers run at every stage, and their fixes are part of the result. | 2026-12-26 |
| D-26 | **Admins and operators see and change watched and threat ranges,** and see the alerts about them. Read-only accounts do neither. As with every shared object, only admins delete (D-11). | 2026-12-26 |
| D-27 | **Failed sign-ins in a row count for a name over all addresses together,** and each further try then waits, 30 seconds at most as shipped. The right password ends the count. **Networks in a list of trusted sources (IPv4 and IPv6) may always try:** their failures count and stand in the audit, and they never wait. ([options](operations/configuration.md)) | 2026-12-26 |
| D-28 | **flo can stand below a path of a site,** such as `https://example.com/flo/`, beside other applications. The proxy takes the path off and names it in `X-Forwarded-Prefix`, as for hirdir. Nothing that flo stores has the path in it. ([guide](operations/install.md)) | 2026-12-28 |
| D-29 | **The web interface sets no cookie.** The browser keeps the secret of the session in its local storage, and the page sends it with each request as `Authorization: Bearer`. So no other site can act for a person, and the CSRF token is gone. The price: a script that runs in a page of the same host name could read the secret, and with a cookie it could not. The content policy of flo runs no script but its own. Beside other applications on one host name, that depends on them too. ([guide](operations/install.md)) | 2026-12-28 |
| D-30 | **A named enterprise server marks new flows only,** when flo gets such servers ([roadmap](ROADMAP.md), F-06). For the time before, people ask for its addresses. | 2026-12-28 |
| D-31 | **An admin can clear the audit, on the command line only** ([guide](guide/admin.md#clear-the-audit)). The clearing itself stays in the audit: who, when, and what went. | 2026-12-28 |
| D-32 (was P-17) | **The total of a label, an organization or a group is the same for every account.** A read-only account never learns that a range is watched or a threat: not from its class, its number, a reason or a lower total. So a range that a label, a group or another source names too shows to it as any other range does, without that class, and so do the panels, links, alert rules and pins that name it. A range that only the watch list names, or named when it ended (`WatchOnly` in the published settings), shows as the range around it. What names such a range, the class threat or watched, or a group made of them is not there for it, without a word. The other choice: hide the range on the page of its label too, and let the total be too low without a word. ([addresses](design/addresses.md#rules-for-watched-and-threat-ranges)) | 2026-12-28 |
| D-33 (was P-18) | **A wall and a read-only account never read "No open alert".** They read "No open alert to show here", whether alerts about watched or threat ranges are open or not. "No open alert" could be false there, and a word that comes only when such an alert is open would tell of it. | 2026-12-28 |
| D-34 (was P-23) | **flo trusts a router only as far as its records show what flo needs.** That is: both full addresses, the input interface, bytes and packets, start and end, one way in each record, no sampling, and an active timeout of 60 seconds. [Routers](operations/routers.md) says how to set it. Where a router sends something else, flo does not guess and does not repair: the coverage of that router falls, to 0 when nobody can say how much is wrong, and the page of the router names the setting to change. The other way was to correct each case. There are too many, and each correction can be wrong itself. | 2026-12-28 |
| D-35 (was O-07) | **An admin may open another person's personal dashboard,** and each opening is logged. | 2026-12-28 |
| D-36 | **A page that nobody touches signs out after 30 minutes** (`auth.idle_timeout`). A screen on a wall has a display token, and stays. | 2026-12-28 |
| D-37 | **A token does not end with the account of its maker.** It ends on its own day, a year ahead at most, or when an admin ends it. Whoever changes that account reads which tokens still work. | 2026-12-28 |
| D-38 | **The last day of an address range ends at midnight in the time zone of flo** (`time.zone`), and not in UTC. | 2026-12-28 |
| D-39 | **An open dashboard keeps the screen on,** and so does a wall: no screensaver and no sleep while the page can be seen. Every other page lets the screen sleep. The price: a computer does not lock itself by its screensaver meanwhile. The browser does this over HTTPS only. | 2026-12-28 |

## Proposed

The pilot is planned on these. They need the maintainer's yes before they count as decided.

| ID | Proposal |
|---|---|
| P-01 (was O-01) | **NetFlow v9 and IPFIX only.** No NetFlow v5 and no sFlow. |
| P-02 (was O-03) | **flo reads the bundles of [netops-contract](https://github.com/robert-patrick-texas/netops-contract) and sends no flow records in them.** There are far too many. Totals for a site or circuit could be added later. |
| P-03 (was O-04) | **SvelteKit for the web interface,** as in vakr. It follows from D-24. The cost: TypeScript stays at 6 until Svelte's tools take 7. **Narrower since the trials:** flo draws its charts itself, as SVG or HTML, and only the graph of relationships loads ECharts. The time chart looked the same both ways, and ECharts adds 160 to 185 KB to a page of 140 KB. The cost: flo owns about 4,500 lines of chart code, without their tests. The trials had 750. |
| P-04 (was O-05) | **The nine shared themes,** version 1.2.0. They include Light-cb and Dark-cb. The prototype gives the layout and the chart colors; four chart colors that are too faint on white change. |
| P-05 (was O-06) | **flo's own daily update timer is off by default,** as in vakr. |
| P-06 | **The source of interface names is chosen for each router:** vakr where it polls the router, else flo's own SNMP, the table that the router sends with its flows, or a CSV. flo's own SNMP is off for a router until an admin gives it a credential. |
| P-07 | **Filters by group, label and organization read a summary by address range.** The other summaries hold no addresses. ([data model](design/data-model.md#summaries)) |
| P-08 | **Generated test networks use `198.18.0.0/15` and `2001:db8::/32`.** The three IPv4 documentation ranges hold 768 addresses, too few for 100 sites. `198.18.0.0/15` is [reserved for tests](https://www.rfc-editor.org/rfc/rfc2544.html). |
| P-09 | **Host names come from reverse DNS, for enterprise addresses only.** A lookup of an outside address could tell its owner that someone is looking. Lookups are off as shipped. A host is one question to one name server, with one second for the answer. |
| P-10 | **The pilot has the three roles, with the rights of D-11, D-22 and D-26, and no other limits.** There is no named role, no account limited to one site, and no team. |
| P-11 | **The collector writes the summaries itself, and asks before it sends a batch again.** ClickHouse's deduplication lost batches when the server was killed. No materialized views, no deduplication window. ([data model](design/data-model.md#written-once)) |
| P-12 | **GoFlow2 reads headers, templates and option data. flo's own reader takes the flow records.** It is five times as fast and sees records that are cut short. This narrows D-07. ([components](design/components.md#1-flow-collector)) |
| P-13 | **Summaries by the hour stand beside those by the minute.** Minutes are kept 30 days and hours 400, range pairs by the hour 90. |
| P-14 | **`contract/openapi` is the one source of the API's types.** The Go types and the web's types are made from it, and it names the role of each route. |
| P-15 | **A saved change is in force at once,** as a new version of the settings that an admin can take back. Before saving, a person can see its effect (`dry_run`). There is no list of drafts to publish. Imports that would remove much, or replace an edit, wait for an admin. |
| P-16 | **Each service has a system user of its own,** and `flod` cannot open the settings database. `flo-api` seals a secret with a public key, and only `flo-worker` can open it. ([who runs as whom](../contract/README.md#who-runs-as-whom)) |
| P-19 | **In a chart over time, a color stands for an application, and for nothing else.** The first design also gave each site a color of its own. Nobody can tell a hundred colors apart, and a color would then mean two things. Sites, routers and providers take two neutral colors in turn. Their names stand on the bands and in the key, and the key shows which band is whose. |
| P-20 | **"Not sure" beside a change means that enough is missing to matter:** less than 99% of one of the two periods is covered, or nobody knows how much. Above that, flo says how much is covered, and names a site with a gap where the change is about that site. A network with many routers is seldom complete, so a "not sure" behind each change would soon be read by nobody. |
| P-21 | **When one of several observation domains of a router is silent, that part of the router is missing.** With 2 line cards, one silent card makes the coverage a half, and an event says so. Before, the router counted as complete while one card still sent, and a total could read 0 and "complete". The price: after a card is taken out for good, the site reads incomplete for a day. ([data model](design/data-model.md#coverage)) |
| P-22 | **In the pilot an admin orders one list of sources only: that of address ranges.** It holds CSV, which stays first, the file of a Palo Alto firewall, and Infoblox. The order of the sources of routers and sites is fixed until two of them bring the same field. ([address data](design/addresses.md)) |

O-02, how flo is deployed, is answered by D-16 to D-19.

## Open

| ID | Question | Needed by |
|---|---|---|
| O-08 | **Does flo's own SNMP stay?** The pilot has it (P-06). It can go if every router sends its interface table with the flows, or if vakr polls them all. Phase 0 tests the first. | End of Phase 0 |
| O-09 | **BGP or VRRP between two VMs?** VRRP is simpler, but only where both share one network. | Phase 3 |
| O-10 | **Do data center servers reach the Internet without crossing the hub router?** If they do, no interface role counts that traffic today. ([counting](design/counting.md#data-center-servers-that-skip-the-hub)) | Before the pilot counts data center traffic |
| O-11 | **Do address ranges overlap, or do routers use VRFs?** If so, an address alone does not name a host. flo stores the VRF from the start, but matches ranges without it. | Before partner traffic is counted |
| O-12 | **Who counts what comes from behind the firewall with an enterprise address: servers in a DMZ, and people on a VPN that ends at the firewall?** It arrives on an interface with the role `firewall`, which counts only sources outside. So today nothing counts what they send to the inside. Data quality shows how much it is. Proposed: a scope of its own for such ranges, counted at the firewall. Until then, the scope `internet` counts them, as outside. | Before VPN or DMZ traffic is counted |
| O-13 | **Should one leg of a proxied connection stay out of totals?** The first design said so, and the pilot counts both: each one crossed the network. To leave one out, flo must know every proxy. | After the first use |
| O-14 | **Should a search and a chart use the tags and the function of an address range?** The first design said so, and a change would then show in past traffic at once. The pilot shows them with the range only. In a search, `tag:` already means a flow tag, so they need a word of their own. | After the first use |
| O-15 | **How do the panels that read single flow records stay fast at a billion records?** With 100 million, 95 of 100 pages come within 1.7 seconds for 25 people at once. With a billion it is 7 seconds, and half of the pages take 2. The slowest are Internet, the patterns of Security and a dashboard. Three ways out: (1) **An exact summary** by the hour of whom each host contacted, with the application and who began. Measured with made-up flows: 52 million rows for 7 days beside 696 million records, a tenth of their size on disk, and a quarter of the work for the counts of hosts. It does not help the ports in the patterns of Security, rare ports or conversations. What it costs `flod` is not measured, and a real network can have many more pairs of hosts. (2) A sketch: smaller, and each count then reads "about 250". (3) Such panels ask only when a person opens them. Proposed: (1), after Phase 0 has shown how many pairs a real network has. | Before flo stores more than about 100 million records |
