# Counting each flow once

Count a record only if it arrived on an interface where traffic enters the monitored network. Every packet enters once, however many routers it then crosses, so load balancing and asymmetric routing do not change the total.

In a typical hub-and-spoke enterprise, an Internet flow crosses at least four routers: the field site edge, the data center edge hub, the router just inside the Internet firewall, and the Internet edge router outside it. Large sites add a fifth, the site core.

| Traffic | Site core | Site edge | Data center edge hub | Inside router | Internet edge (outside the NAT) |
| --- | --- | --- | --- | --- | --- |
| Within a large site | **Counted** | | | | |
| Large site to Internet | **Counted** | Kept | Kept | Kept | Separate |
| Small site to Internet | | **Counted** | Kept | Kept | Separate |
| Internet to a site | Kept | Kept | Kept | **Counted** | Separate |

- **Counted:** adds to inside totals.
- **Kept:** stored for interface and path views.
- **Separate:** the outside view of the same traffic, never added to inside totals.


A router can also measure what comes in by an interface [where it leaves](#measured-where-it-leaves). The role of that interface decides all the same.

Every record is stored. The `counted` flag is set at ingest, so summary tables only add rows. Changing an interface role later means rebuilding the summaries for the affected period from stored records.

## Interface roles by router position

| Position | Counts traffic arriving from | Does not count traffic arriving from |
| --- | --- | --- |
| Large site core | Users and local servers | Site edge, other core router |
| Site edge with a core behind it | Any LAN attached directly to it | Site core, WAN |
| Site edge without a core | Users and local servers | WAN, peer router |
| Data center edge hub | Data center servers | WAN, inside router, cloud edge router |
| Cloud edge router | Cloud networks | WAN, data center edge hub |
| Inside router at the firewall | Internet firewall: sources outside, and sites behind it | Data center and WAN |
| Internet edge router | Feeds the outside totals only | Never adds to inside totals |

The second row is the easiest to get wrong. If the edge interface facing a site core keeps an entry role, and flo has no address of that interface, all outbound traffic from that site counts twice. With its address in the settings, the peer router rule keeps the record of the core, and only the count moves to the edge.

An Internet edge router is a trap too: each of its interfaces has the role `outside`, also the one that faces the firewall. With the role `firewall` there, translated outbound traffic would add to inside totals. The one exception is a link to a second Internet edge router: it has the role `router`, or what comes in by one and leaves by the other would add to the outside totals twice.

**A site with a line of its own to the Internet** gives that port the role `firewall`, and not `outside`: what comes in there enters the monitored network. The public address of the site is a range `registered-no-nat` with its site.

The hub interface facing a cloud edge router is the same trap. Cloud edge routers export flows, so they count traffic from cloud. If the hub also treats that link as an entry, cloud traffic counts twice.

## Address scopes

Registration does not tell flo how to treat an address. Two facts do: is the range routed inside the enterprise, and does the Internet firewall translate it? An enterprise range with no explicit setting is treated as translated when it is IPv4, because NAT is the default at the firewalls. A global IPv6 range, in `2000::/3`, passes without NAT (D-75), and `fc00::/7` is private. Where a firewall does translate IPv6, give the range the scope `registered-internal`.

| Scope | Seen inside | Seen outside | How flo treats it |
| --- | --- | --- | --- |
| Private: RFC 1918 and other ranges not routed on the Internet | Yes | Only as a firewall NAT address | Enterprise host; never matched to an outside record |
| Registered, internal only | Yes | Only as a firewall NAT address | Same as private; never labeled with a public ASN |
| Registered, passed without NAT | Yes | Yes, unchanged | Enterprise host; the two sides match directly by address and port |
| Registered, assigned at the firewall for NAT | No | Yes | Labeled as outbound user pool or published server; outside totals only |

**A private range that enters at the firewall is outside.** A partner behind a VPN to the firewall sends from private addresses. Give that range the scope `internet`, or the inside router would take it for enterprise traffic that comes back, and nothing would count it.

These scopes need three rules:

- **Check enterprise prefixes before public ASN data.** Otherwise a registered range used only inside shows up as an Internet destination.
- **Show when an internal-only range appears untranslated at the Internet edge.** The page Data quality does, and no alert rule. It means a NAT gap, a route leak or a spoofed source.
- **Say which public address leads to which server.** Inbound server NAT is firewall configuration, not a log. The form of a [server](servers.md), a CSV or a Palo Alto configuration extract lets flo join both sides for those servers. Outbound user traffic that is translated still cannot be joined.

**Without NAT flo can say more:** which inside host an outside flow belongs to, and what the firewall stopped. The scope changes these words and findings, and never a total: each flow counts once, inside.

A separate class marks ranges as threat, watched or extranet. Prefixes, sites, classes and tags come from ranked sources, with CSV highest. The design is in [addresses](addresses.md).

Working without NAT logs costs less than it seems:

- **Outside traffic with no inside match.** For untranslated addresses, this is traffic the firewall blocked or answered itself.
- **Internet use by internal host.** The inside router supplies this in full, with the real remote address. What is lost is which outside circuit carried a given translated flow. flo should not guess at it, because many users reach the same service at once.

## Data center servers that skip the hub

The table counts data center servers at the hub router. A server that reaches the inside
router by another way, such as a data center core switch, is counted nowhere (D-42).

**Proposed:** give the inside router's interface toward the data center the role `hosts`
where no hub traffic arrives on it. Where both kinds arrive on one interface, a role alone
cannot decide, and flo would also need to look at the source range. Settle this with the
real layout, before the pilot counts that traffic.

## Time, tunnels and proxies

- **Spread bytes over the life of the flow.** A record exported after 60 seconds holds 60
  seconds of bytes. Charted by export time in 10-second steps, a steady 100 Mbps transfer
  shows as spikes of 600 Mbps. The [data model](data-model.md#bytes-are-spread-over-time)
  has the rule.
- **Count a tunnel once.** On a router that ends encrypted tunnels, the same traffic can
  appear inside the tunnel and again as ESP or GRE outside it. The outer interface keeps its
  role, such as `wan`, and the interface of the tunnel gets the role `tunnel`. Both are kept
  and not counted. A page about the router shows the outer packets, which fill the line.
- **Give the far end of a tunnel over the Internet a range:** `registered-no-nat`, with its site.
  Else its public address is outside, and the inside router counts the outer packets too.
- **A web proxy hides the real destination.** The flow shows the proxy as the other end.
  Label the proxy's address, so that a page can say so.
- **Multicast counts once, on arrival,** however many interfaces it leaves by.

## What flo cannot see

Traffic that never crosses a monitored router: local traffic at a site without a core
router, traffic within one subnet, switched data center traffic, and remote users who go
straight to a cloud service. The pages say so where it matters.

**What a firewall handles alone** crosses no router inside: a DMZ and the Internet, and a person on a VPN whose tunnel ends at the
firewall and who goes on to the Internet from there. It is in the outside totals.

## Sites behind a firewall

**A DMZ and the people on a VPN are sites of their own,** such as "DMZ East" and "VPN East". Each says whose firewall it lies behind
(D-64), or whose firewalls. What its addresses send counts where it arrives from one of them: on an interface with the role `firewall` of a router of
that gateway, once.

An example, with the address of a person on the VPN, 198.51.100.10 (VPN East, behind DC1), and a server in DC1, 192.0.2.20:

| Step | The router sees | It counts |
| --- | --- | --- |
| 1. The person asks the server | The inside router of DC1, on `firewall`, source 198.51.100.10 | Yes: VPN East lies behind DC1 |
| 2. The hub gets it | The hub of DC1, on `router` | No |
| 3. The server answers | The hub, on `hosts`, source 192.0.2.20 | Yes, as for each server |
| 4. The answer leaves to the firewall | The inside router, on `router` | No |
| 5. The person asks for a server of DC2 by its public address, and the firewall of DC2 turns that back | The inside router of DC1 first, on `firewall` | Yes |
| 6. It comes back from the firewall of DC2 | The inside router of DC2, on `firewall`, source 198.51.100.10 | No: VPN East does not lie behind DC2 |

- **The gateway is a name, and not a yes or no.** Else step 6 would count the packet of step 5 again.
- **A site behind a firewall has no site behind it.** It can lie behind several firewalls, 8 at most (D-85), such as a pool whose people come in at the nearest gateway. Then what it
  sends counts where it arrives from any of them.
- **Nowhere else.** On `hosts` and `cloud` such traffic is kept, also at a router inside the DMZ: the same packet arrives from the firewall too. So the
  mark hangs on the record and the settings alone, and not on which router stood where at the time. Counting the past again never doubles it.
- **The price:** what never crosses the firewall does not count, such as traffic between two networks of one DMZ. Where a router or an interface sees all
  traffic of a DMZ, it gets the role `hosts`, and the site no gateway. Never both.
- **A gateway has no date.** A DMZ that really moves to another data center gets a new site there. When the old site just gets the new gateway, and somebody counts the
  past again, its older flows are in no total: they came from another firewall.
- **Data quality lists the rest:** what comes from a firewall with an enterprise address and does not count, and what a site behind a firewall sends around it.

[flows.md](../../contract/flows.md) has the cases 21 to 23, and 11 for what a firewall turns back.

## Several ways in: the rule in three parts

An enterprise can have one pool behind several gateways, and data centers whose server networks are joined. Then a role alone does not say whether a packet has counted. Two settings
do, and **nothing changes until an admin sets one of them:**

1. **A site can lie behind several firewalls** (D-85). One exception: a packet for a public address that another firewall of the same list translates counts there, after that firewall turned
   it back.
2. **An interface with the role `hosts` or `cloud` can count only sources at sites that an admin names** (D-86). Every other source is kept there: it must count where it entered.
3. **The next router counts it,** when the record goes on to an address of such an interface of another router, at any site, that takes this source, and when it leaves by an interface with the
   same role.

The rule needs the record and the settings alone, so counting the past again gives the same marks. Each hour flo checks on a sample whether each conversation counted once (D-87).
[Ways](ways.md) has the reasons, what was tried, and what is left. [flows.md](../../contract/flows.md) has the cases 28 to 38.

## Measured where it leaves

A router can make a record of a packet as it arrives, and one as it leaves. The first one counts, as a rule. But on some interfaces the router cannot measure what arrives, such
as on a tunnel whose packets carry MPLS labels. **An interface can say that what arrives there is measured where it leaves** (D-66):

| The record is made | The interface that the packet came in by is measured | Mark |
| --- | --- | --- |
| On arrival | As it arrives, which is usual | By the role of that interface |
| On leaving | As it arrives | *extra* |
| On leaving | Where it leaves | By the role of that interface, as if it had been made on arrival |
| On arrival | Where it leaves | *extra* |

- **It is about the interface that the packet comes in by,** and not the one that it leaves by. So one LAN to another counts by its arrival, and the answer of the Internet by its leaving, in
  one router and by one monitor on each LAN.
- **One of the two records counts, whatever the router sends.** When somebody adds the monitor that was missing, nothing doubles.
- **All other rules hold:** the scope of the source, the site behind a firewall, the peer router.
- **The mark hangs on the record and the settings alone,** and not on what a router measured at some time. So the record says at which end of the router it was made. Both records of a packet
  can have other addresses, because the router can translate between the two. So when old flows are counted again, for a range or a site too, all records of a site come along of which one
  still goes by an older setting.
- **Multicast that leaves is *extra* each time.** It has a record for each interface that it leaves by. As it arrives, it counts once.
- **The coverage:** a router lacks something when only the other end of it reports. It also lacks something when nothing reports the answers of the Internet at all. So in ten minutes in which 20 records or
  more went out by such a line, and the router made no record of leaving traffic, its coverage is 0. flod and a rebuild use the same rule (`counting.NoAnswers`). What ends at the router, with the output
  interface 0, proves nothing: it never leaves.
- **A LAN that sends and never reports what leaves by it,** while another one does, is named on Data quality and in each answer about the site. The coverage stays: nobody knows how much goes there.
- **An answer of the Internet that left and does not say where it came in** counts nowhere, and the coverage falls by it. All other records without an input interface lack nothing: what came out of the
  tunnel, what the router itself sends, and multicast.
- **An interface without a role** lowers the coverage by its records of both ends there: nobody knows which of them should count.
- **The price:** what comes from the Internet by such an interface, and leaves by one without a monitor, counts nowhere. What comes from the data center has counted there.

[flows.md](../../contract/flows.md) has the cases 24 to 27. [Routers](../operations/routers.md#both-directions-on-the-lans) says how to set the router.

## Where matching flows still helps

With no sampling, perfect matching inside the NAT gives the same totals as entry counting. Entry counting is simpler because it decides from one record and never revisits it. Matching earns its place in two jobs inside the NAT: tracing the path, and filling a gap when a counting router is silent.

In a test of 2 million synthetic flows, entry counting counted every flow exactly once. Three shortcuts did not:

| Shortcut | Error in total bytes |
| --- | --- |
| Add up every router | +225% |
| Match on address and port across both sides of the NAT | +38% |
| Leave the edge interface facing a site core marked as entry | +7% |

The sizes depend on the assumed mix: one site in five with a core, half of their traffic local, and 70% of Internet flows translated. Repeat the test on a real capture.

Keep sampling off. In a separate test at 1:100 sampling, matching overstated volume by 93%, because two routers sample different packets.

Entry counting has one cost: when a counting router goes silent, its traffic disappears from totals. Detect this from the coverage record, then add the same traffic from the next router on the path and mark it as substituted. Site-local traffic seen only by a core cannot be recovered this way.

## Cases that break the simple rule

| Case | Handling |
| --- | --- |
| Two routers at a site pass traffic to each other over the user LAN | Keep, and do not count, a record that arrives on `hosts` or `cloud` when its next hop is an address of an interface with the role `hosts` or `cloud` on another router of the site. Only then does that router count it: a next hop on a `router` interface, such as from a core to its edge, changes nothing. It needs the addresses of the interfaces, link-local and shared ones too: from vakr, SNMP or a CSV. Where they are missing, Data quality and the coverage say so |
| A second router passes traffic from the WAN on over the user LAN, or both report one multicast packet | Counts twice. A known limit, on Data quality as `wrong-site` where the source shows it ([why](../../contract/flows.md)) |
| Traffic leaves to a firewall and comes back | Give firewall-facing interfaces a service role; count only sources outside the enterprise, and those of [sites behind that firewall](#sites-behind-a-firewall) |
| Proxy or load balancer rewrites addresses | Both legs count: each one is traffic that crossed the network. Give the address a label, so that a page can say so. Leaving one leg out of totals is open (O-13) |
| A router meters traffic when it leaves, beside or instead of when it arrives | Such a record gets the mark *extra*: stored, and in no summary and no total. The router is reported. Where the interface that the traffic entered by is not metered at all, nothing counts, so the coverage of the router is 0. An interface can ask for these records: [measured where it leaves](#measured-where-it-leaves) |
| A router samples | Its records are stored as sent and never multiplied. Its coverage is 1 divided by the rate, so each total that it touches is incomplete, and says so |
| Copies of an export packet | Drop when router, domain, sequence number, export time and a hash of the packet are all the same. The sequence number alone is not enough: in IPFIX it counts data records, so a template and the next data packet can share one, and it starts again after a restart. A router sends each packet once, so a copy is a fault: the page of the router and Data quality say how many came, and `flo status` names the router while they come |
| A router has two exporters or two monitors that both lead to flo, such as an old one that was left in its settings | The same record comes again within 15 to 30 seconds, with the same start, amounts and length: drop the second one, and name the router. A router with several chips can make two such records of a moment, and both count: so a record of less than a second is a double only while longer ones come twice too. Two flow monitors with other timeouts make other records, and flo cannot tell: that counts twice |
| A router counts one flow on several of its chips | Each part is a record of its own, and all of them count |
| A record has an amount that no router can have seen, such as fewer bytes than packets | It waits for the template, which may have changed. When the same one comes again, the record gets the mark *extra*: in a sum it could run over. The good records of its set count |
| Each record of a long flow has the start of the whole flow | flo learns that once for each router. A record then begins where the one before ended (`before_ms`), or one active timeout before its end when that one is not known. The start stays as it was sent. When the amounts grew in 40 such records in a row, over five timeouts at least, they are those of the whole flow, and nothing counts: the coverage is 0 |
| A router sends something else that flo cannot count | The coverage falls, and the page of the router says what to change ([list](../operations/routers.md#what-flo-says-when-a-router-sends-something-else)). `internal/exporter/lacks.go` has each case |

**Outside means the scope `internet`,** and nothing else (`Scope.Outside`). The role `firewall` counts by it, and by the site of the source. A NAT address of the firewall, a multicast group and a link-local address are not outside.

**Built-in check:** bytes entering the monitored network should roughly equal bytes leaving it. Leave out what goes to a peer router of the same site, and to a NAT address of the firewall: it comes back. A persistent gap means a wrong role, a missing exporter or real packet loss.
