# Flows, worked through

What each part must make of the usual cases. The tests of `internal/enrich`, `internal/flogen` and `internal/query` begin with
these. [counting.md](../docs/design/counting.md) has the rules.

**The network.** S01 and S02 are small field sites. Each has an edge router with one interface for `hosts` and one for the
`wan`. S01 has a second router, r02, on the same user LAN. S10 is large: a core router (`hosts`, and `router` toward its edge),
and an edge router (`router` toward the core, and `wan`). DC1 is a gateway with a hub (`hosts`, `wan`, and `router` toward the
inside router and the cloud edge), an inside router (`router` toward the hub, `firewall`), an Internet edge router (`outside` on
both sides) and a cloud edge router (`cloud`, and `router` toward the hub).

"Counts" is the one record with the mark *counted*. The others are *kept*, unless the last column says otherwise. "Row" is the
row of `site_pair`.

| # | Traffic | Counts, and where it arrived | Row | Nothing selected | Other records |
|---|---|---|---|---|---|
| 1 | A PC in S01 to a server in DC1 | s01-r01, `hosts` | S01 > DC1 | near S01, out | hub: `wan` |
| 2 | The server's answer | hub, `hosts` | DC1 > S01 | near S01, in | s01-r01: `wan` |
| 3 | A PC in S01 to the Internet | s01-r01, `hosts` | S01 > outside | near S01, out | hub, inside: kept. Internet edge: *outside*, from the firewall's address at DC1, out |
| 4 | The Internet's answer to S01 | inside, `firewall`, source outside | outside > S01 | near S01, in | Internet edge: *outside*, in. hub, s01-r01: kept |
| 5 | S01 to S02 | s01-r01, `hosts` | S01 > S02 | near S01, out | s02-r01: `wan` |
| 6 | Between two subnets of S01 | s01-r01, `hosts` | S01 > S01 | near S01, out | none |
| 7 | A PC in S01 sends to r02, which passes it over the LAN to r01 | s01-r01, `hosts` | S01 > DC1 | near S01, out | s01-r02: `hosts`, but its next hop is r01: kept |
| 8 | A PC in S10 to DC1 | S10's core, `hosts` | S10 > DC1 | near S10, out | S10's edge: `router`. hub: `wan` |
| 9 | A cloud server to S01 | cloud edge, `cloud` | the cloud's site > S01 | near S01, in | hub: `router`. s01-r01: `wan` |
| 10 | The Internet to a published server in DC1 | inside, `firewall`, source outside | outside > DC1 | near DC1, in | Internet edge: *outside*, in, to the public address |
| 11 | S01 to the public address of that server, turned back at the firewall | s01-r01, `hosts` | S01 > DC1 | near S01, out | inside, `firewall`, source S01: kept |
| 12 | S02 sends all of it through an encrypted tunnel to the hub | s02-r01, `hosts`, the inner packet | S02 > DC1 | near S02, out | hub: the outer packet on `wan`, and the inner one on the tunnel, also `wan` |
| 13 | A camera in S01 sends multicast | s01-r01, `hosts` | S01 > none | near S01, out | each router on the way: kept |
| 14 | A partner behind a VPN to the firewall, to DC1 | inside, `firewall`, scope `internet` | outside > DC1 | near DC1, in | |
| 15 | A PC with a private address that no range covers, to DC1 | s01-r01, `hosts` | not known > DC1 | near DC1, in | hub: kept. Listed under Unknown traffic |

**One selection changes the view, never the total.** Number 5 with S02 selected: near S02, in. With S01 and S02 selected: near
S01, out, once.

**In time.** Take number 1 as one transfer of 6,000,001 bytes from 10:00:30 to 10:02:30, and a router with an active timeout of
60 seconds. The router sends two records, so it is two flows. A record from 10:00:30 to 10:01:30 with 3,000,001 bytes gives
1,500,000 to the minute of 10:00 with the flow, and 1,500,001 to 10:01. In `range_pair_5m` and `site_pair_1h` it is one row with all
3,000,001 bytes.
