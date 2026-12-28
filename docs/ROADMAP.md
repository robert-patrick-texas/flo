# Roadmap

What comes after the pilot. [PILOT.md](PILOT.md) says what the pilot has, and
[DECISIONS.md](DECISIONS.md) holds the open questions (O-) and the proposals (P-).
What the pilot teaches in a real network comes first, and changes this list.

## Known limits of the pilot

| Limit | Until then |
|---|---|
| At a billion stored records, 25 people at once wait up to 7 seconds for 95 of 100 pages (O-15) | Up to about 100 million records all pages are fast. With more, choose shorter periods |
| One server. A restart can lose flows when the buffer is too small | `flo doctor` checks the buffer. What was lost is counted and shown |
| VPN users and servers behind the firewall count nowhere (O-12) | Data quality lists them |
| Both legs of a proxied connection count (O-13) | |
| A router that adds up the bytes of its long flows is known after 40 such records in a row. flo then corrects the last 12 minutes. At a site with one or two long flows, the time before that stays too high and says "complete" | [Set each router](operations/routers.md) as the guide says, and look at its page after the first hour |
| Two flow monitors of one router with different timeouts count each packet twice, and nothing says so. Their records look like the parts of one flow that a Juniper router sends from two chips | Have one monitor on each interface, as the [guide](operations/routers.md) does |
| Two routers behind one address are seen in NetFlow v9 only, and not in IPFIX. Their traffic looks like that of one router | Give each router an address of its own |
| The minute in which a silent router comes back can lack up to 10 seconds of its traffic and say "complete" | The minutes of the silence before it say that they are incomplete |
| When the server of flo stands still for more than 5 seconds, as a virtual machine does for a snapshot of its memory, the packets that waited look late. The flows of these seconds can stand some seconds beside their time | Take snapshots without the memory, or stop flo before |
| The clock of a router is known to a second or two. So that much of its traffic can stand in the minute beside its own | Set NTP on each router. The total of a longer period is right |
| A copy of a packet counts twice when `flod` restarts between the two | Only a fault of the network makes copies. The page of the router names those that flo saw |
| A damaged file of the flow database is a fault of flo, but the period does not say "incomplete" | `flo status` names the table. Bring its rows back from a backup |
| After the flow database lost flows, a corrected day can show its old total and "complete" until its correction ran again | The page Admin, Jobs shows when that is done. It begins within a minute |
| A correction that somebody cancelled half way is not repeated after such a loss | Start it again |
| Infoblox, Palo Alto, Junos and each model of router are tested with made-up answers only | The first use proves them. [Phase 0](PHASE-0.md) says how |
| The browser takes the file of an export whole before it saves it, and shows no progress | Keep the page open. For a gigabyte or more, take shorter periods, one after the other |

## Next

1. **Measure real routers** ([Phase 0](PHASE-0.md)), and correct what they show.
2. **Decide O-15,** before many routers send.
3. **Two servers** (D-15), and the traffic of a silent router filled in from another one.
4. **Single sign-on,** and the identity of people behind an address.
5. **Other sources and targets:** NetBox, Nautobot, cloud flow logs, a SIEM.

## Wishes from the first look at the pilot

From the maintainer, 2026-12-28. "Small" is a change in one place, "middle" touches the API or the settings, "large" needs a design first. Nothing here is built yet. Decided: F-06 marks new flows only (D-30), and an admin can clear the audit on the command line (D-31).

| No. | Wish | What flo does today | What to do | Size |
|---|---|---|---|---|
| F-01 | Keep a share or an amount of the disk free | `retention.disk_percent` (70 as shipped) says how full the disk may get. flo looks each minute. When the disk is fuller, it removes the oldest day of flow records, one every ten minutes. 25% free is 75 there. It takes no amount such as 100 GB, and it never shortens the summaries | Take an amount too. Add a largest size for the data of flo itself. When the flow records are not enough, shorten the largest summary next. Show the limit in Collector health, beside the days that are left | Middle |
| F-02 | Careful name lookups | Done: only enterprise addresses, never one from outside; in the background and never when a page opens; the name servers of the host, or those in `worker.dns_servers`; a name is kept for 7 days, "no name" for one, and renewed only while the host has traffic. Not done: lookups are on as shipped, one may take 3 seconds, and there is no list of names and no way to clear | (a) Off as shipped, one second at most, one question. (b) Names from a CSV or a table come first. (c) A button and a command to clear the names, all or by range, and an option for how long they stay | (a) small, (b) and (c) middle |
| F-03 | From a server in Admin to its page in Insight | The addresses in Published servers are plain text | Make each inside address a link to One server | Small |
| F-04 | ICMP as a protocol of a published server | The form offers TCP, UDP, SCTP and ESP. The API takes every protocol, and wants port 0 where there are no ports | Add ICMP and ICMPv6, and hide the ports where a protocol has none | Small |
| F-05 | Published servers under Definitions | Only admins see the page and change it. The API lets everybody read the list already | Move the page. Operators change it, everybody sees it, and a click shows the traffic. Imports stay with the admins. This changes the table of rights (P-10) | Middle |
| F-06 | Enterprise servers: a name for addresses and ranges, with a protocol and ports if wanted | A label names addresses and ranges, without ports, and works for past flows too. A tag takes addresses, protocols and ports together, but marks new flows only. Neither is called a server | One page Servers for both kinds, with and without a public address. An entry marks the flows that arrive from then on (D-30). The page says so, and leads to the same addresses in Explore for the time before. To mark stored flows again can come later | Large |
| F-07 | One mark in all graphs of Collector health | Each graph has a mark of its own | Share the moment between the five graphs, for the mouse and the keys. They have the same points in time already | Small |
| F-08 | Use the width for the text under a title | One rule stops these texts at 72 characters. Measured at 1920 pixels: 8 pages under Admin and Definitions carry a few words over to a second line, and some notes in panels do too | Let the text go to about 120 characters, and let the browser leave no single word on the last line | Small |
| F-09 | Long lists | Every list under Admin loads 500 rows, scrolls inside its panel, and has "Show more" for the next 500. Most have a search. With more than 500 rows a click on a column does not sort: the first of those loaded need not be the first of all. Audit, Jobs and Versions are always newest first | Let the API sort, so that a click works on lists of any length | Middle |
| F-10 | Take the file of a past import, change it, import it again | flo keeps the file of the newest 20 imports of each source and kind, and has no button for it. "Save what flo has now" gives the data of today as a CSV | A button "Save the file" on the page of an import, for admins | Small |
| F-11 | How long past imports stay | In the list for 730 days (`retention.audit_days`). The file and the plan of the newest 20 of each source and kind. A plan that nobody applied ends after 30 days | Say it on the page | Small |
| F-12 | How long the audit stays, and clearing it by hand | 730 days (30 to 3,660), then a nightly job removes the oldest. It can be narrowed by text, person, action, kind and time. Nobody can clear it | Say it on the page, and add "Save as CSV". And a command for admins, such as `flo audit clear --before 2027-01-01` (D-31): it says how many entries go, asks, and leaves one entry of its own with who cleared what. The pages get no button | Small |
| F-13 | How many published settings stay | Every version stays in the list for good. "Go back" works for the newest 50 | Say it on the page, and mark where "Go back" ends | Small |
| F-14 | How many jobs stay | 30 days after their end, and the last good run of each routine job for good. The name lookup alone writes 144 a day, about 4,300 in 30 days, and buries the rest | Show the jobs that people asked for and those that failed first. Put the routine runs of one kind into one row | Middle |

**A good order:** first the small ones in one go (F-03, F-04, F-07, F-08, F-10 to F-13, and F-02 a). Then F-05, F-09 and F-14, which change the same lists. Then F-01 and the rest of F-02. F-06 last: it needs its design first.

## Smaller things that were put aside

- The chart of one circuit over time, its forecast and the graph of hosts cannot be pinned to an investigation.
- Two pages can differ a little on a 95th percentile when parts of a quarter of an hour are not known.
- The ranges, circuits and carriers have no page of their own.
- An admin has no command to remove old data while no router sends.
