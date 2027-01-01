# Roadmap

What comes after the pilot. [PILOT.md](PILOT.md) says what the pilot has, and
[DECISIONS.md](DECISIONS.md) holds the open questions (O-) and the proposals (P-).
What the pilot teaches in a real network comes first, and changes this list.

## Known limits

| Limit | Until then |
|---|---|
| At a billion stored records, 25 people at once waited up to 7 seconds for 95 of 100 pages (O-15) | Up to about 100 million records all pages are fast. With more, choose shorter periods |
| A packet of a server that leaves over the WAN and then crosses a joined server network to a third data center counts twice | Data quality names it under [Counted once](design/ways.md#counted-once-flo-checks-itself). No setting mends it |
| The ranges and margins by which flo judges a tunnel, and 90 to 102 percent of the counter, are worked out and not measured | An admin can [change them](design/first-week.md#limits-of-the-checks) |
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
| When a correction of stored flows failed, and its tag, range or site was deleted since, nobody can start it again. Its warning stays for 30 days | The warning says which one it was, and for which time |
| At a router that measures on its LANs only, what comes in by its own line to the Internet and leaves by an interface without a monitor counts nowhere, and so does multicast from there | Measure arriving traffic on every interface where the router can. [Routers](operations/routers.md#both-directions-on-the-lans) says when |
| Infoblox, Palo Alto, Junos and each model of router are tested with made-up answers only | The first use proves them. [Phase 0](PHASE-0.md) says how |
| Data quality, "In against out" and "Unknown traffic", add up what is left when the flow records of a part of the period went by their age | Choose a period within `retention.flow_days`. For records that went early, flo refuses the period and says from when on they are whole |
| A period of more than 3 days begins where the summaries by the hour begin, also when those by the minute reach further back. Only a long `retention.minute_days` leads to this | The page says from when on it has numbers |
| When a correction stopped half way and the records of its day then went by their age, the pages say for that day that a correction is not done | The next correction of any day ends it |
| When `flo-worker` is killed during `flo flows remove`, the result names only what went after that | The audit has the numbers from before the start |
| The browser takes the file of an export whole before it saves it, and shows no progress | Keep the page open. For a gigabyte or more, take shorter periods, one after the other |

## Next

1. **Measure real routers** ([Phase 0](PHASE-0.md)), and correct what they show.
2. **Decide what is left of O-15:** ports, rare ports and conversations, before many routers send.
3. **Two servers** (D-15), and the traffic of a silent router filled in from another one.
4. **Single sign-on,** and the identity of people behind an address.
5. **Other sources and targets:** NetBox, Nautobot, cloud flow logs, a SIEM.

## Wishes from the first answers about a real network

From the maintainer, 2026-12-28. Each needs its design first. "Middle" touches the API or the settings, and "large" touches more. The numbers that are missing here are built: the [changelog](../CHANGELOG.md) has them.

| No. | Wish | What flo does today | What to do | Size |
|---|---|---|---|---|
| F-17 | Ranges by VRF (O-11) | The VRF of each flow is stored and can be searched. Ranges do not know it | A range can name its VRF. Routers number their VRFs each in their own way, so flo needs the names from them | Large |
| F-18 | Proxies, forward and reverse (O-13) | Both legs count. A label or a [server](design/servers.md) can name a proxy, with its public address | A list of proxies with front and back addresses. A page says what went through one | Middle |
| F-19 | Cloud networks | A cloud network is a site, and the role `cloud` counts what comes from it. Address lists of providers name the far end | Provider, region and account for each network, and how it is connected: a private line, a tunnel over the Internet, or not at all. Then the flow logs of the clouds, for what no router sees (D-42) | Large |
| F-20 | Pass summaries on to long-term storage (D-43) | Alerts go out by webhook and syslog. Flows and summaries stay in flo | Send summaries by syslog or HTTP to a system such as Splunk. Off as shipped. A receiver that is slow or away never costs a flow | Middle |
| F-21 | Accounts that see chosen sites only | Every account sees all sites (D-53). The API decides what a role may do, and every question to the flow database carries who asks | An account has a list of sites. The API adds it to each question, and closes each route that is not made for such an account yet. The far end shows with the name of its site (D-65) | Large |
| F-22 | A second, simple web interface for customers and executives | One web interface, for technical staff. It has no way to the data but the API | A few pages that only read, with the same charts, at an address of its own. It comes after F-21, because a page protects nothing: the API does. Customers also need single sign-on | Large |
| F-25 | Leave out the records that count nowhere | flo stores each record. A router with `input` and `output` on every interface sends about twice as many as it needs to, and flo counts half of them | An option for each router: flo drops a record of leaving traffic that does not count. Off as shipped, because such records show faults of the router. Real routers first | Middle |

**A good order:** F-17 before a guest or tenant network is counted. F-21 before F-22, and both after the first use.

## Smaller things that were put aside

- The chart of one circuit over time, its forecast and the graph of hosts cannot be pinned to an investigation.
- Two pages can differ a little on a 95th percentile when parts of a quarter of an hour are not known.
- The ranges, circuits and carriers have no page of their own.
- The list of sources shows the first 200, and does not say that there are more.
- While somebody loads more of a long list, a row can move to a page that is loaded already. It is then missing until the list loads again.
- The page Interfaces begins with the traffic of the past day. With more than 5,000 interfaces it says each time that these are too many, and shows the usual order.
- **VPN and partners:** when a tunnel gets another address, its older days stay as they were counted with the old one, and the page does not say so. flo would have to keep since when a tunnel is as it is.
- When two hosts' records of the oldest hour begin at different minutes, "kept since" can be some minutes late.
- **VPN and partners with about 100 partners:** flo asks for each one by itself, and after 15 seconds it says "Not measured" for the rest. One question for all of them would mend it.
- When all lists of sites are taken away, a count of the past by one role can make a packet count nowhere or twice. The [guide](operations/routers.md) says what to do. flo would have to keep which
  interface had a list.
- **After `retention.minute_days` or `hour_days` is raised,** a late batch can make an old day look whole that is there only in part.
- The ways by gateway can add up to a few bytes less than the record, because each part is rounded down.
- **Path with a label or an organization for the other end:** when that one has addresses at a site and outside, flo takes the site for the end. Routers that stand side by side then follow each other, each
  marked as a guess. The amounts are right.
- A picture of "When a route changed" on Path does not say between which ends.
- **Servers:** when `flo-worker` is away for longer than the flow records are kept, what went in that time is missing by server. When it is back, the servers are counted from the oldest whole day of flow records on. Pages say so, and no longer show the older amounts, although the tables still have them. `server_counted` could keep the time that is missing.
- In the list of servers by site, a server at two sites shows its whole traffic under both.
- A public address from the file `published-servers` or from a firewall holds from its import on. So its server shows less than its address had, or 0 bytes, for the time before, and the list does not say why. The file `servers` has no such limit.
- The clash of two servers is a text above the form. The row with the address is not marked.
