# Flows, worked through

What each part must make of the usual cases. The tests of `internal/enrich`, `internal/flogen` and `internal/query` begin with
these. [counting.md](../docs/design/counting.md) has the rules.

**The network.** S01 and S02 are small field sites. Each has an edge router with one interface for `hosts` and one for the
`wan`. S01 has a second router, r02, on the same user LAN. S05 is small too, and has a line of its own to the Internet: `hosts`,
`wan`, and `firewall` for the port to the Internet, where its router translates addresses. S06 has a tunnel to the data center, with the role `tunnel`, a line like that of S05, and two LANs. Its router
measures both directions on the LANs and nothing on the tunnel and the line, and the settings say of these two that they are measured where the traffic leaves (D-66). S10 is large: a core router
(`hosts`, and `router` toward its edge), and an edge router (`router` toward the core, and `wan`). DC1 is a gateway with a hub
(`hosts`, `wan`, and `router` toward the inside router and the cloud edge), an inside router (`router` toward the hub,
`firewall`), two Internet edge routers (`outside` toward the firewall and toward the Internet, and `router` on the link between
the two) and a cloud edge router (`cloud`, and `router` toward the hub). The cloud edge router stands in DC1 and belongs to the
site of the cloud: the coverage of what a site sends comes from the counting routers of that site. S99 has no router in flo.
DMZ1 and VPN1 lie behind the firewall of DC1, and their sites say so (D-64). They have no router: DMZ1 has servers, and VPN1 the people on a VPN.

**The cases 28 to 36 have several ways in.** DC2 is a gateway in the form of DC1. DC3 has a hub, an inside router and a firewall. The server networks of DC1, DC2 and DC3
are joined: the hub of each has an interface with the role `hosts` on that one network, and it counts only sources at these three sites (`only_sites`, D-86). CLOUD1 has
an edge router at DC1 and one at DC2, and each counts only sources in CLOUD1 on its interface with the role `cloud`. POOL1 has the people of a service who come in at the
nearest gateway: it lies behind DC1 and DC2 (`behind_ids`, D-85).

"Counts" is the one record with the mark *counted*. The others are *kept*, unless the last column says otherwise. "Row" is the
row of `site_pair`.

**The peer router rule.** A record that would count is kept, and not counted, when its next hop is an address of an interface with
the role `hosts` or `cloud` on another accepted router of the same site. Only then does that router count the packet. This holds
for `firewall` too: a site with a line of its own to the Internet can have a second router on its user LAN. A next hop on an interface with another role changes nothing: S10's core sends to its edge, and the hub of DC1 to the
inside router, and neither of those counts it. A retired router is no peer.

**The rule of the two ends.** A router can make a record of a packet as it arrives, and another one as it leaves. The interface that the packet came in by says which one gets the mark
that its role gives: that of the arrival, as a rule. The other one is *extra*, also when it is the only one. Input interface 0, and multicast that leaves, are *extra* on leaving always.

**The rule of the firewall.** Three things arrive on an interface with the role `firewall`, and the source tells them apart:

| Source | What it is | Mark |
|---|---|---|
| Outside | An answer of the Internet, or a partner | counted |
| At a site that lies behind the firewall of the site of this router, whichever other gateways it has | Traffic of a DMZ or a VPN | counted, with the exception below |
| At any other site, or at none | Traffic that the firewall turned back. It has counted at its entry | kept |

**What comes from a site behind a firewall counts there, and nowhere else.** On `hosts` and `cloud` it is kept, whichever router has them and wherever flo has that
router: the same packet arrives from the firewall too. The mark follows from the record and the settings alone, so a rebuild gives what a new record would get.

- **It must be one of its own gateways.** With a yes or no alone, what DMZ1 sends to DC2, and the firewall of DC2 turns back, would count twice.
- **One exception, for a site with several gateways.** The destination is a public address of ours that another gateway of the same site translates: its range has the scope
  `firewall-nat` and the site of that gateway. Then the packet does not count yet. That firewall turns it back, and there it counts (number 29). Give the public
  addresses of servers in a DMZ the site of the DMZ, and not that of its gateway: such a packet goes into the DMZ and is never turned back, so it would count nowhere.
- **The peer router rule does not touch these sources.** The peer counts on `hosts` and `cloud`, and so nothing of them. When the gateway passes such a packet over
  its LAN to a second router, the first one counts it.
- **What never crosses the firewall does not count,** such as traffic between two networks of one DMZ, or a DMZ with an interface of its own on a router. Data
  quality lists it. Where a router or an interface sees all traffic of a DMZ, give it `hosts` and the site no gateway. Never both.

**The rule of the source.** An interface with the role `hosts` or `cloud` counts every source, as a rule. With `only_sites` it counts only what comes from these sites, by the
site of the source range. Every other source is kept there: it must count where it entered. An address that no range covers counts nowhere, and Data quality lists it. This is for a
network that traffic crosses on its way to another data center.

**The next router counts it.** With `only_sites`, the peer router rule reaches further. A record that would count is kept when its next hop is an address of an interface
with `only_sites` on another accepted router, at any site, and that interface counts this source, and the record leaves by an interface with the same role. So a
packet that goes from one hub to the next one over the joined server network counts once, at the last of them. Without `only_sites` nothing of this holds, and the rule is that of one site.

**Nothing changes until an admin sets one of these.** A network without them gets the same marks as before, record by record.

| # | Traffic | Counts, and where it arrived | Row | Nothing selected | Other records |
|---|---|---|---|---|---|
| 1 | A PC in S01 to a server in DC1 | s01-r01, `hosts` | S01 > DC1 | near S01, out | hub: `wan` |
| 2 | The server's answer | hub, `hosts` | DC1 > S01 | near S01, in | s01-r01: `wan` |
| 3 | A PC in S01 to the Internet | s01-r01, `hosts` | S01 > outside | near S01, out | hub, inside: kept. Internet edge: *outside*, from the firewall's address at DC1, out |
| 4 | The Internet's answer to S01 | inside, `firewall`, source outside | outside > S01 | near S01, in | Internet edge: *outside*, in. hub, s01-r01: kept |
| 5 | S01 to S02 | s01-r01, `hosts` | S01 > S02 | near S01, out | s02-r01: `wan` |
| 6 | Between two subnets of S01 | s01-r01, `hosts` | S01 > S01 | near S01, out | none |
| 7 | A PC in S01 sends to r02, which passes it over the LAN to r01. In IPv4, and in IPv6, where the next hop is r01's link-local address | s01-r01, `hosts` | S01 > DC1 | near S01, out | s01-r02: `hosts`, but its next hop is the `hosts` interface of r01: kept |
| 8 | A PC in S10 to DC1 | S10's core, `hosts`. Its next hop is the edge's interface with the role `router`: no peer | S10 > DC1 | near S10, out | S10's edge: `router`. hub: `wan` |
| 9 | A cloud server to S01 | cloud edge, `cloud` | the cloud's site > S01 | near S01, in | hub: `router`. s01-r01: `wan` |
| 10 | The Internet to a published server in DC1 | inside, `firewall`, source outside | outside > DC1 | near DC1, in | Internet edge: *outside*, in, to the public address |
| 11 | S01 to the public address of that server, turned back at the firewall | s01-r01, `hosts` | S01 > DC1 | near S01, out | inside, `firewall`, source S01: kept |
| 12 | S02 sends all of it through an encrypted tunnel to the hub | s02-r01, `hosts`, the inner packet | S02 > DC1 | near S02, out | hub: the outer packet on `wan`, and the inner one on the interface of the tunnel, role `tunnel` |
| 13 | A camera in S01 sends multicast | s01-r01, `hosts` | S01 > none | near S01, out | each router on the way: kept |
| 14 | A partner behind a VPN to the firewall, to DC1 | inside, `firewall`, scope `internet` | outside > DC1 | near DC1, in | |
| 15 | A PC with a private address that no range covers, to DC1 | s01-r01, `hosts` | not known > DC1 | near DC1, in | hub: kept. Listed under Unknown traffic |
| 16 | A server in DC1 to the Internet | hub, `hosts`. Its next hop is the inside router's interface with the role `router`: no peer | DC1 > outside | near DC1, out | inside: `router`. Internet edge: *outside*, out |
| 17 | The Internet to S05 by its own line | s05-r01, `firewall`, source outside | outside > S05 | near S05, in | none. The destination is S05's public address: a range `registered-no-nat` with the site S05 |
| 18 | S02 sends through a backup tunnel over the Internet to the hub, behind the firewall of DC1 | s02-r01, `hosts`, the inner packet | S02 > DC1 | near S02, out | Internet edge: *outside*, the outer packet. inside: `firewall`, but its source is S02's public address, a range `registered-no-nat` with the site S02: kept. hub: the outer packet on `router`, the inner one on `tunnel` |
| 19 | The Internet to a server in DC1, in by one Internet edge router and out by the other | inside, `firewall` | outside > DC1 | near DC1, in | the first Internet edge router: *outside*, once. The second one: `router`, kept |
| 20 | A PC in S99 to DC1 | nobody | none | not in the total | hub: `wan`, kept. S99 has a row in `coverage_1m` for out with `expected` 0, so each total says that it lacks S99 |
| 21 | A person on VPN1 to a server in DC1 | inside, `firewall`, source behind it | VPN1 > DC1 | near VPN1, out | hub: `router`. The tunnel of the VPN is in the outside totals, by its outside addresses |
| 22 | The answer of a server in DMZ1 to S01 | inside, `firewall`, source behind it | DMZ1 > S01 | near S01, in | hub: `router`. s01-r01: `wan`. What S01 sent before counted at s01-r01, and left inside by `firewall` |
| 23 | A person on VPN1 to the Internet: the gateway of the VPN gives it to the inside router, which sends it out by the firewall | inside, `firewall`, source behind it | VPN1 > outside | near VPN1, out | Internet edge: *outside* |
| 24 | The Internet to a person at S06 by its own line | s06-r01, on leaving by the LAN. It came in by `firewall`, source outside | outside > S06 | near S06, in | none. The destination is the person, or S06's public address, as in number 17 |
| 25 | A server in DC1 to the same person | hub, `hosts` | DC1 > S06 | near S06, in | s06-r01: on leaving by the LAN, `tunnel`: kept |
| 26 | One LAN of S06 to the other one | s06-r01, `hosts`, on arrival | S06 > S06 | near S06, out | s06-r01: on leaving: *extra* |
| 27 | As number 24, and somebody has the router measure what arrives on the line too | s06-r01, on leaving by the LAN | outside > S06 | near S06, in | s06-r01: on arrival on the line: *extra* |
| 28 | A person of POOL1 comes in at DC2, to a server there | dc2-inside, `firewall`, source behind it | POOL1 > DC2 | near POOL1, out | dc2-hub: `router` |
| 29 | The same person to the public address of a server in DC1, in at DC2 | inside of DC1, `firewall`, source behind it, after that firewall turned it back | POOL1 > DC1 | near POOL1, out | dc2-inside: `firewall`, but the destination is an address that the firewall of DC1 translates: kept. The hubs, and the inside router of DC1 toward its firewall: kept |
| 30 | As number 29, but the server is in DC3, whose firewall is none of the gateways of POOL1 | dc2-inside, `firewall`, source behind it, as it came in | POOL1 > DC3 | near POOL1, out | dc3-inside: `firewall`, source at a site that does not lie behind it: kept |
| 31 | S01 to CLOUD1, out by DC1. The answer comes in at DC2 | s01-r01, `hosts`. The answer: the cloud edge at DC2, `cloud` | S01 > CLOUD1, CLOUD1 > S01 | near S01, out, and in | the hubs: kept |
| 32 | S01 to DC2, by way of DC1 and the cloud between the two | s01-r01, `hosts` | S01 > DC2 | near S01, out | the cloud edge at DC2: `cloud`, but it counts CLOUD1 only: kept |
| 33 | S01 to CLOUD1, by DC1 and the server network to DC2 | s01-r01, `hosts` | S01 > CLOUD1 | near S01, out | dc2-hub: `hosts`, but it counts DC1 to DC3 only: kept |
| 34 | A server of DC1, whose way out is the hub of DC2, to S01 | dc2-hub, `hosts`: it names DC1 | DC1 > S01 | near S01, in | s01-r01: `wan` |
| 35 | A server of DC1 to S01, by the hub of DC1, and then over the server network to the hub of DC2 | dc2-hub, `hosts` | DC1 > S01 | near S01, in | dc1-hub: `hosts`, but its next hop is the interface of dc2-hub, which counts this source: kept. s01-r01: `wan` |
| 36 | S01 to the Internet, out by DC1. The answer comes in at DC2, and crosses to DC1 | s01-r01, `hosts`. The answer: dc2-inside, `firewall`, source outside | S01 > outside, outside > S01 | near S01, out, and in | all others on the way: kept |
| 37 | S01 and S02 to one outside address: S01 by DC1, S02 by DC2. S05 to it too, by its own line | s01-r01, s02-r01 and s05-r01, `hosts`. The answers: inside, dc2-inside and s05-r01, `firewall` | each site > outside, and back | near each site, out, and in | the hubs: kept |
| 38 | One conversation of S01 with the Internet, whose packets share the load over DC1 and DC2 | s01-r01, `hosts`, once. Of the answers, inside and dc2-inside each count their own packets | S01 > outside, outside > S01 | near S01, out, and in | the hubs: kept, each with its part |

**Numbers 37 and 38 hold without any of the new settings.** What a host sends counts where it enters, whichever gateway it leaves by, and what comes back counts at the firewall
where it comes in. `gateway` in [`query.md`](query.md) shows by which one each site goes.

**What a site sends is complete** only when every router reports where it can enter: those of all of its gateways, and each interface that names it in `only_sites`.

**Number 23 needs the inside router on the way.** Where the firewall ends the VPN itself and sends the traffic straight to the Internet, no router inside sees it.
Then it is in the outside totals only, by the address of the firewall. The same holds for what a DMZ and the Internet send each other. flo counts what a router
reports (D-42).

**The address of a far tunnel end is an enterprise range.** Without the range of number 18, S02's public address is outside, and
the inside router counts the outer packet as well: 1,000 bytes would be 2,056. The same holds for the public address of a site
with a line of its own.

**What counts twice, and flo cannot tell** (each one is on the page Data quality as far as a record shows it):

- A packet of a server that enters, leaves over the WAN, and then crosses a joined server network to a third data center. The check "Counted once" on Data quality names it.
- Two routers on one LAN that both report a multicast packet. A router that does not pass it on may say so with output interface
  0. Look at a real one before you build on that: a router that passes it to several interfaces may send 0 too.
- The way back of number 7: r01 gets traffic from DC1 on `wan` and passes it over the LAN to a subnet behind r02. r02 gets it on
  `hosts` from an address of DC1, and counts it again. It shows as `wrong-site`. The role alone decides (D-04): with a rule on the
  source, each wrong range in the address data would take real traffic out of the totals.
- Two flow monitors of one router with different timeouts that both send to flo: their records differ, so each packet counts twice.
  Two exporters or two monitors that send the same records count once, and flo names the router.
- What comes in through a firewall, goes out through that firewall again and is turned back once more: it enters twice, by its source. Only a loop of
  the routes does that. It holds for the Internet and for a site behind the firewall.
- What two routers of one gateway pass to each other over the network of their firewall. Both have the role `firewall` there, and the peer router rule looks at
  `hosts` and `cloud` only. Give the two a link of their own.
- What the Internet sends through the data center to S06, if the router names the line as the input interface of what came out of the tunnel. Nobody has asked a real router yet.
- A packet and its copy, when `flod` restarts between the two. A router sends each packet once, so a copy is a fault of the network, and flo
  says so. It knows the last packets of each router only while it runs.

**What counts nowhere at a router such as that of S06:** what comes in by the line and leaves by an interface without a monitor, and multicast from there. And where a record of leaving traffic does
not say where it came in, an answer of the Internet. flo knows it by its source, and the coverage falls by that part.

**A router that measures both directions and does not say which one a record is of** makes wrong totals, in one way or the other: each record then looks like one of an arrival. flo says so.

**One selection changes the view, never the total.** Number 5 with S02 selected: near S02, in. With S01 and S02 selected: near
S01, out, once.

**In time.** Take number 1 as one transfer of 6,000,001 bytes from 10:00:30 to 10:02:30, and a router with an active timeout of
60 seconds. The router sends two records, so it is two flows. A record from 10:00:30 to 10:01:30 with 3,000,001 bytes gives
1,500,000 to the minute of 10:00 with the flow, and 1,500,001 to 10:01. In `range_pair_5m` and `site_pair_1h` it is one row with all
3,000,001 bytes.

A router can name the start of the whole flow in both records. The second one then says 10:00:30 to 10:02:30, and flo begins it where the
first one ended: `before_ms` is 60,000. The start stays as it was sent. When flo does not know the first one, the second one covers the last active
timeout before its end, which is the same here.

## What flogen sends beside these

- Every flow above in IPv4 and in IPv6, as named scenarios. The network has a pair of Internet edge routers, a site with a line of
  its own, a tunnel over the WAN and one over the Internet, and a site without a router.
- The truth of a site is that of number 5: S02 has the flow as in, S01 as out. A test asks once for each site. The rows of one
  ranking by `near.site` are lower.
- Where packets are left out on purpose, `SentBy.missing` says what the total lacks, and `Expect.share` what the coverage reads.
- With `collector.clock = "traffic"`, every router's clock is right or behind. A scenario with a clock that is ahead uses the
  system clock.
- Each run ends with one packet that holds only a template, sent 4 minutes after the last flow, so that the health of the last
  minutes is written.
