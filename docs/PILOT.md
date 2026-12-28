# The pilot

**Goal:** one server in a real network that receives flows, counts them right, and shows
them so well that people want to use it. Their experience shapes the next version.

The pilot goes wide (D-25): most of what an operator needs is there from the first day. It
is built for the plan's sizes (D-21) and starts with far fewer routers.

**Correct totals come first.** A page that is missing costs less than a number that is
wrong. So the order of the build is fixed: right totals, then use, then reach.

## What it includes

| Part | Included |
|---|---|
| **Collector** `flod` | NetFlow v9 and IPFIX on UDP 2055 and 4739, IPv4 and IPv6. Keeps only registered routers; others wait in a list. Loss, templates, timeouts and clock of each router. Adds site, range, category, tags, interface role and the counted mark. Spool on disk, then ClickHouse. Capture files |
| **Settings** | PostgreSQL. Regions, sites, locations, routers, interfaces with dates, circuits, address ranges, organizations, labels, groups, categories, tags, dashboards, investigations, alerts, accounts. Each change is checked, given a version and logged |
| **Sources** `flo-worker` | CSV for sites, ranges, organizations, labels, routers, interfaces, circuits and published servers; hirdir's exchange file; interfaces from vakr; flo's own SNMP v2c and v3; Infoblox; a Palo Alto configuration extract; the address lists of Microsoft, AWS, Google and Cloudflare; AS data from a file; host names from reverse DNS |
| **Query and API** `flo-api` | One query for every chart, table and command. Any two periods compared. Coverage in every answer. Sign-in, three roles, service tokens, settings, live updates, export, audit. An OpenAPI document |
| **Command line** `flo` | `status`, `routers`, `top`, `flows`, `conversations`, `compare`, `usual`, `explain`, `path`, `internet`, `security`, `capacity`, `server`, `alerts`, `import`, `site`, `tag`, `category`, `firewall`, `disabled`, `user`, `config`, `setup`, `doctor`, `check health`, `spool`, `backup`, `restore`, `capture`, `self-update`, `demo`, `version`. Table, JSON, JSON Lines and CSV output |
| **Text interface** `flo tui` | Overview, router health, rankings with pivot, host and interface detail, live |
| **Web interface** | Explore; dashboards with a builder, versions and wall displays; Internet and cloud; relationships; security; capacity; path; hosts, servers and applications; investigations; labels, groups, applications, tags and organizations; alerts; data quality; admin. ([Screens](design/screens.md)) |
| **Alerts** | Rules for traffic, circuits, silent routers, threat and watched addresses, unusual hosts. Shown in the web, the command line and `check health`. Sending by webhook or syslog is off until an admin turns it on |
| **Package** | One `.deb` for Ubuntu 26.04 with systemd units. `flo setup` adds the two databases. `flo self-update` from signed releases, with a health check and rollback |
| **Test traffic** `flogen`, and `flo demo` | A generated network whose true totals are known. The demo fills flo with it, clearly marked, so that people can try every page before a router sends |

## What it leaves out

| Left out | Why, and until then |
|---|---|
| Two servers | One server comes first (D-15). A restart of the server loses the flows sent during it. The parts that two servers need are in place |
| Traffic of a silent router filled in from another | It needs real paths. The page shows the gap |
| Single sign-on, and identity of people | The other tools have none yet. Local accounts |
| NetBox, Nautobot, cloud flow logs | Not used today |
| Archive, and output to a SIEM | Export to CSV and JSON |
| Scripts that make an Incus container for flo (D-19) | The [guide](operations/install.md#in-an-incus-container) says what differs there |

**Built, but not proven on the real thing:** Infoblox, Palo Alto, Junos, and each Cisco
model are tested against made-up answers only. The first use in a network proves them, and
the guides say so.

## Tests before it is installed

All of these use generated traffic. Name the machine beside each result. Where each test
lives, and what runs it: [testing](development/testing.md).

| ID | Test | Passes when |
|---|---|---|
| PT-01 | Totals. `flogen` sends one simulated day of the whole network | Bytes, packets and flows equal the truth file exactly: in total, and by site, application, interface, organization and group |
| PT-02 | Hard cases: copies, late packets, router restarts, long transfers, tunnels, two routers at a site, and the rest of the [list](design/requirements.md#test-flows-with-a-known-answer) | Each case has the right total, or the page says what is missing |
| PT-03 | Load: 100,000 records a second for one hour, and 250,000 for 15 minutes | No record is lost without being reported, and the spool empties after the burst |
| PT-04 | Restart `flod` under load, with systemd holding the socket | The number of lost records is known for each buffer size |
| PT-05 | Stop ClickHouse for 10 minutes under load | Nothing is lost, and nothing is counted twice. The coverage and the rate of that hour are those of a run without the stop. The same with an empty spool folder after a restart |
| PT-06 | Pages, with 10 days and one billion records stored, and 25 people at once | 95% of page loads take under 2 seconds. A filter by group, label or organization counts too |
| PT-07 | A heavy search during the load of PT-03 | The collector loses nothing |
| PT-08 | Install, set up, update, back up, restore and remove in a clean Ubuntu 26.04 | Each step works from the guide alone. Removing keeps settings and data. A restore brings back settings and roles, and a spool that is read again counts nothing twice. A site and a range that are added after the restore get numbers that no stored flow has |
| PT-09 | Security: sign-in, roles, bad packets, bad files, limits | No role can do more than its table allows. No packet or file stops a service. No secret is in a log or an answer |
| PT-10 | The web interface in the nine themes, by keyboard, at 390, 1440 and 1920 pixels wide | Every page works, and says so when data is loading, empty, partial, failed or refused |
| PT-11 | One capture file, read by `flod`, and its payloads sent to the collector of [nfdump](https://github.com/phaag/nfdump) (Ubuntu's nfdump cannot read the file itself) | Both report the same flows, packets and bytes |
| PT-12 | The [questions flo must answer](design/requirements.md#the-questions-flo-must-answer), one by one, on the demo network | Each one has an answer in the web, and the command line gives the same numbers |
| PT-13 | Alerts: each kind of rule, with a planted cause | One alert for each cause, none without one, and it closes when the cause ends |
| PT-14 | Self-update from one test release to the next, and a forced failure | The new version runs with all data, and the failure rolls back by itself. One of the two releases has a higher format of the settings file and the spool: `flod` collects right after the update and right after the rollback. What is added after the rollback gets new numbers |

## Installing it

1. Prepare one Ubuntu 26.04 server with AVX2 and local NVMe. Start with 16 vCPU, 64 GB of
   memory and 2 TB; [sizing](design/architecture.md#sizing) says when that is too small.
2. Install the `.deb`, then run `flo setup`.
3. Import ranges, organizations and routers.
4. Point two routers of different models at it. Do the first steps of
   [Phase 0](PHASE-0.md).
5. Add routers a few at a time, up to 10 to 20.
6. Give five people an account, and ask them the questions below.

## What we want to learn

| Question | How we find out |
|---|---|
| Do the totals agree with what operators know? | Compare a site's day with its circuit graphs in vakr |
| Which of the [questions flo must answer](design/requirements.md#the-questions-flo-must-answer) does it answer now? | Operators try each one. Write down where they stop |
| Which pages do people open, and which never? | Count page views on the server itself. Nothing is sent outside |
| How many flows does each router really send? | Phase 0 |
| What is wrong or missing in the address data? | The Data quality page: unknown ranges, interfaces with no role, unclassified share |
| How much work is it to run? | Note each step that needed a person |

Each answer becomes a line in the roadmap or a decision. That list starts the next version.
