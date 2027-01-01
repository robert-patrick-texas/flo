# First week: is a new router measured right?

**flo looks at each new router for 7 days and says what is right, what to change, and what it cannot judge** (D-79). It also proposes where the traffic of an
interface is measured (D-78). The page First week stands under Admin, right after Routers.

## The checks

**Each check says Good, Fix or Not known.** What is not known is never Good.

| Check | Good when | From |
|---|---|---|
| Sends | A packet came in the past minute | The state of today |
| Fields | No field that flo needs is missing, and each record says its direction where that matters | What the collector learned |
| Timeouts | The active one is 60 seconds or less and the inactive one 15 or less, each with a tenth more | The same |
| Clock | The clock of the router is right | The same |
| Loss | Less is lost than Data quality takes for a fault, and nothing is sampled. When the router names no sampling, the check says so | The same |
| Roles and direction | Each interface with traffic has a role, and no proposal is open | The settings, and the flow records of the past hour |
| Counted once | flo found no mistake at this router in its [sample](ways.md#counted-once-flo-checks-itself) | The flow records of the past hour |
| Bytes | flo has 90 to 102 percent of what the interface counted, over the last whole hour that both have | The interface summary by the hour, against the counters |

- **It is another view of the faults on Data quality,** and never a second rule: both are made from one list (`faultsOf` in `internal/api`).
- **The checks look at the past hour.** So a router that somebody mended is Good within the hour.
- **A finding that no change at this router mends does not count against it.** Traffic that counted nowhere and came in over the WAN is a matter of the routers at its
  source.
- **Fix shows what to type,** for Cisco IOS XE and for Junos, because flo does not know the maker. The lines come from [Routers](../operations/routers.md), and a test
  holds the page and the guide together.
- **The 7 days begin with the first packet,** or when an admin accepted the router, whichever is later. A router with a Fix stays on the page until it is mended.
- **In a terminal:** `flo routers check [ROUTER]`. Its exit status is 1 while something says Fix, so a script can wait for it.
- `GET /routers/checks` gives the same. Only admins see it.

### Bytes against the counter

**Not known** is the answer in these cases:

| Case | Why |
|---|---|
| No circuit on the interface | flo reads the counters of no other |
| Nobody reads the counters | It needs SNMP, or vakr |
| A tunnel ends at this router, or IPsec fills the line | No flow record has the encrypted packets, so the counter is always higher |
| A counter that began again, a reading over two hours, another index within the hour, or less than 1 MB | The two would not be about the same traffic |

A flow has no layer 2 bytes, so flo adds 18 to each packet, as the page of the interface does. Else a line with small packets is never good. Traffic of
the router itself is in no flow: that is why 90 percent is still good. The number is an estimate until real routers send.

**A counter can leave out layer 2 too,** as Junos does by default. So where flo has too much with the 18 bytes and the right part without them, it compares
without them.

## Proposals: where the traffic is measured

An interface says where its arriving traffic is measured: **As it arrives,** or **Where it leaves** ([why](counting.md#measured-where-it-leaves)). The flow records say
how each one was made, so flo can see which of the two is right:

| In the past hour, for what came in by the interface | flo proposes |
|---|---|
| 100 records or more, all made as traffic left | Where it leaves |
| 100 records or more, all made as traffic arrived, and the interface says "Where it leaves" | As it arrives |
| Both kinds | Nothing. The router has a monitor too many, and flo says which |
| Records that do not say their direction | Nothing. First the field "match flow direction" |
| Fewer than 100 records | Nothing yet |

- **Only an interface with a role gets a proposal.** One with the role `hosts` or `unused` never does. One with the role `cloud` never gets "Where it leaves": a LAN and
  a cloud are measured as traffic arrives.
- **An admin confirms one, some or all, or turns them down.** Check says first what changes, and whether stored flows count again too. flo changes nothing by itself.
- **A proposal that was turned down stays away** until the interface gets another role.
- They stand on First week, on the admin page of the router, and on Admin, Interfaces. `GET /interfaces/proposals`, `POST /interfaces/measured`.

## Limits of the checks

**An admin can change the numbers by which flo judges** (D-84), under Admin, Settings, Limits, or with `flo limits set`.

| Limit | As shipped | From, to |
|---|---|---|
| New routers: days | 7 | 1 to 90 |
| Bytes against the counter: lowest | 90% | 50 to 100 |
| Bytes against the counter: highest | 102% | 100 to 150 |
| What each way of wrapping adds to a packet of a [tunnel](vpn.md#when-do-the-two-sides-fit): lowest and highest | See there | 0 to 300 bytes |
| Tunnel: less than expected, still fits | 10% | 0 to 50 |
| Tunnel: more than expected, still fits | 25% | 0 to 200 |

- **A change works at once and counts nothing again.** Each one is a line in the audit.
- **Only the numbers that differ from those shipped are stored,** so an update can bring better ones to whoever never changed them.
- **Where a limit judges, the page shows it:** "98% of what its interfaces counted. Good: 90 to 102%". Everybody sees the limits, and only admins change them.
- **No other number is a setting.** Timeouts of 60 and 15 seconds are what flo needs, and no judgement. The limits of the disk are options of the server.

## Known limits

- Nobody has tried the lines for NTP, for taking a sampler away, and for changing monitors on a real router yet.
- First week is made for some hundred routers. With 5,000 it does not answer in time.
- "Counted once" says "Not looked at yet" for up to an hour after a router is new, and for a minute after `flo-api` started.
- A mended router can keep its Fix for up to an hour.
- Nobody knows of a counter whether it has layer 2. So with small packets the check misses a part: with 80 bytes a packet, a counter without layer 2 hides a loss
  of up to 26%, and one with it hides up to 25% that is there twice.
