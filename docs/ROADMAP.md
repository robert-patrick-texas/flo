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
| After the flow database lost flows, a corrected day can show its old total and "complete" until its correction ran again | `flo jobs` shows when that is done. It begins within a minute |
| A correction that somebody cancelled half way is not repeated after such a loss | Start it again |
| Infoblox, Palo Alto, Junos and each model of router are tested with made-up answers only | The first use proves them. [Phase 0](PHASE-0.md) says how |
- **The browser takes the file of an export whole before it saves it,** and shows no progress. A file of a gigabyte or more takes a while, and the page must stay open. A link with a key for one use could do it better.

## Next

1. **Measure real routers** ([Phase 0](PHASE-0.md)), and correct what they show.
2. **Decide O-15,** before many routers send.
3. **Two servers** (D-15), and the traffic of a silent router filled in from another one.
4. **Single sign-on,** and the identity of people behind an address.
5. **Other sources and targets:** NetBox, Nautobot, cloud flow logs, a SIEM.

## Smaller things that were put aside

- The chart of one circuit over time, its forecast and the graph of hosts cannot be pinned to an investigation.
- Two pages can differ a little on a 95th percentile when parts of a quarter of an hour are not known.
- The ranges, circuits and carriers have no page of their own.
- An admin has no command to remove old data while no router sends.
