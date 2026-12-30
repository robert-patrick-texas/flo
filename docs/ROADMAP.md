# Roadmap

What comes after the pilot. [PILOT.md](PILOT.md) says what the pilot has, and
[DECISIONS.md](DECISIONS.md) holds the open questions (O-) and the proposals (P-).
What the pilot teaches in a real network comes first, and changes this list.

## Known limits

| Limit | Until then |
|---|---|
| At a billion stored records, 25 people at once wait up to 7 seconds for 95 of 100 pages (O-15) | Up to about 100 million records all pages are fast. With more, choose shorter periods |
| One server. A restart can lose flows when the buffer is too small | `flo doctor` checks the buffer. What was lost is counted and shown |
| Both legs of a proxied connection count (O-13) | |
| A router that adds up the bytes of its long flows is known after 40 such records in a row. flo then corrects the last 12 minutes. At a site with one or two long flows, the time before that stays too high and says "complete" | [Set each router](operations/routers.md) as the guide says, and look at its page after the first hour |
| Two flow monitors of one router with different timeouts count each packet twice, and nothing says so. Their records look like the parts of one flow that a Juniper router sends from two chips | Have one monitor on each interface, as the [guide](operations/routers.md) does |
| Two routers behind one address are seen in NetFlow v9 only, and not in IPFIX. Their traffic looks like that of one router | Give each router an address of its own |
| The minute in which a silent router comes back can lack up to 10 seconds of its traffic and say "complete" | The minutes of the silence before it say that they are incomplete |
| When the server of flo stands still for more than 5 seconds, as a virtual machine does for a snapshot of its memory, the packets that waited look late. The flows of these seconds can stand some seconds beside their time | Take snapshots without the memory, or stop flo before |
| The clocks of two routers can differ by a second. A contact with a threat in the last second before a full minute can get through and stand after it at the router outside. An alert that opens in that minute then says that the firewall stopped it | The page Security has the right answer a minute later |
| While a correction of stored flows holds up new ones for more than 8 minutes, the last two minutes before it can say "missing" at a site that was quiet, where a router is measured on its LANs only | Start the correction again |
| The clock of a router is known to a second or two. So that much of its traffic can stand in the minute beside its own | Set NTP on each router. The total of a longer period is right |
| A copy of a packet counts twice when `flod` restarts between the two | Only a fault of the network makes copies. The page of the router names those that flo saw |
| A damaged file of the flow database is a fault of flo, but the period does not say "incomplete" | `flo status` names the table. Bring its rows back from a backup |
| After the flow database lost flows, a corrected day can show its old total and "complete" until its correction ran again | The page Admin, Jobs shows when that is done. It begins within a minute |
| A correction that somebody cancelled half way is not repeated after such a loss | Start it again |
| At a router that measures on its LANs only, what comes in by its own line to the Internet and leaves by an interface without a monitor counts nowhere, and so does multicast from there | Measure arriving traffic on every interface where the router can. [Routers](operations/routers.md#both-directions-on-the-lans) says when |
| Infoblox, Palo Alto, Junos and each model of router are tested with made-up answers only | The first use proves them. [Phase 0](PHASE-0.md) says how |
| The browser takes the file of an export whole before it saves it, and shows no progress | Keep the page open. For a gigabyte or more, take shorter periods, one after the other |

## Next

1. **Measure real routers** ([Phase 0](PHASE-0.md)), and correct what they show.
2. **Decide O-15,** before many routers send.
3. **Two servers** (D-15), and the traffic of a silent router filled in from another one.
4. **Single sign-on,** and the identity of people behind an address.
5. **Other sources and targets:** NetBox, Nautobot, cloud flow logs, a SIEM.

## Wishes from the first look at the pilot

From the maintainer, 2026-12-28. "Small" is a change in one place, "middle" touches the API or the settings, "large" needs a design first. The numbers that are missing here, and part (a) of F-02, are built: the [changelog](../CHANGELOG.md) has them. Decided: F-06 marks new flows only (D-30).

| No. | Wish | What flo does today | What to do | Size |
|---|---|---|---|---|
| F-01 | Keep a share or an amount of the disk free | `retention.disk_percent` (70 as shipped) says how full the disk may get. flo looks each minute. When the disk is fuller, it removes the oldest day of flow records, one every ten minutes. 25% free is 75 there. It takes no amount such as 100 GB, and it never shortens the summaries | Take an amount too. Add a largest size for the data of flo itself. When the flow records are not enough, shorten the largest summary next. Show the limit in Collector health, beside the days that are left. Add a command that removes old flow records: while no router sends, nothing removes them today | Middle |
| F-02 | Careful name lookups | Lookups are off as shipped. They ask only about enterprise addresses, in the background and never when a page opens: one question to one name server, with one second for the answer. A name is kept for 7 days, "no name" for one, and renewed only while the host has traffic. There is no list of names and no way to clear | (b) Names from a CSV or a table come first. (c) A button and a command to clear the names, all or by range, and an option for how long they stay | Middle |
| F-05 | Published servers under Definitions | Only admins see the page and change it. The API lets everybody read the list already | Move the page. Operators change it, everybody sees it, and a click shows the traffic. Imports stay with the admins. This changes the table of rights (D-53) | Middle |
| F-06 | Enterprise servers: a name for addresses and ranges, with a protocol and ports if wanted | A label names addresses and ranges, without ports, and works for past flows too. A tag takes addresses, protocols and ports together, but marks new flows only. Neither is called a server | One page Servers for both kinds, with and without a public address. An entry marks the flows that arrive from then on (D-30). The page says so, and leads to the same addresses in Explore for the time before. To mark stored flows again can come later | Large |
| F-09 | Long lists | Every list under Admin loads 500 rows, scrolls inside its panel, and has "Show more" for the next 500. Most have a search. With more than 500 rows a click on a column does not sort: the first of those loaded need not be the first of all. Audit, Jobs and Versions are always newest first | Let the API sort, so that a click works on lists of any length | Middle |
| F-14 | How many jobs stay | 30 days after their end, and the last good run of each routine job for good. Where name lookups are on, they alone write 144 a day, about 4,300 in 30 days, and bury the rest | Show the jobs that people asked for and those that failed first. Put the routine runs of one kind into one row | Middle |

**A good order:** first F-05, F-09 and F-14, which change the same lists. Then F-01 and F-02. F-06 last: it needs its design first.

## Wishes from the first answers about a real network

From the maintainer, 2026-12-28. Each needs its design first.

| No. | Wish | What flo does today | What to do | Size |
|---|---|---|---|---|
| F-16 | VPN and zero trust access by pool | The tunnel is in the outside totals, and the people in it are a range inside. Nothing joins the two | A list of gateways, each with its outside addresses and its inside pools. A page sets the volume of both beside each other, and never adds them. Where an outside address also carries other traffic, such as outbound NAT, the page says that the outside part is not known | Middle |
| F-17 | Ranges by VRF (O-11) | The VRF of each flow is stored and can be searched. Ranges do not know it | A range can name its VRF. Routers number their VRFs each in their own way, so flo needs the names from them | Large |
| F-18 | Proxies, forward and reverse (O-13) | Both legs count. A label can name a proxy, and a published server its public address | A list of proxies with front and back addresses. A page says what went through one | Middle, with F-06 |
| F-19 | Cloud networks | A cloud network is a site, and the role `cloud` counts what comes from it. Address lists of providers name the far end | Provider, region and account for each network, and how it is connected: a private line, a tunnel over the Internet, or not at all. Then the flow logs of the clouds, for what no router sees (D-42) | Large |
| F-20 | Pass summaries on to long-term storage (D-43) | Alerts go out by webhook and syslog. Flows and summaries stay in flo | Send summaries by syslog or HTTP to a system such as Splunk. Off as shipped. A receiver that is slow or away never costs a flow | Middle |
| F-21 | Accounts that see chosen sites only | Every account sees all sites (D-53). The API decides what a role may do, and every question to the flow database carries who asks | An account has a list of sites. The API adds it to each question, and closes each route that is not made for such an account yet. The far end shows with the name of its site (D-65) | Large |
| F-22 | A second, simple web interface for customers and executives | One web interface, for technical staff. It has no way to the data but the API | A few pages that only read, with the same charts, at an address of its own. It comes after F-21, because a page protects nothing: the API does. Customers also need single sign-on | Large |
| F-24 | A second firewall location for a DMZ or a VPN pool | A site names one gateway (D-64). While its traffic comes in at another one, as in an outage, it is in no total, and Data quality says so | A site can name a second gateway | Middle |
| F-25 | Leave out the records that count nowhere | flo stores each record. A router with `input` and `output` on every interface sends about twice as many as it needs to, and flo counts half of them | An option for each router: flo drops a record of leaving traffic that does not count. Off as shipped, because such records show faults of the router. Real routers first | Middle |
| F-26 | flo says where to set "Where it leaves" | An admin sets it for each tunnel and line (D-66), or for all of them with one CSV file | flo sees which interfaces a router reports and in which direction. It proposes the setting, and an admin confirms it | Middle |

**A good order:** F-20 and F-16 first. F-17 before a guest or tenant network is counted. F-21 before F-22, and both after the first use.

## Smaller things that were put aside

- The chart of one circuit over time, its forecast and the graph of hosts cannot be pinned to an investigation.
- Two pages can differ a little on a 95th percentile when parts of a quarter of an hour are not known.
- The ranges, circuits and carriers have no page of their own.
