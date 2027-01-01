# Routers

A router sends flows to flo, an admin accepts it, and each of its interfaces gets a role. Then its traffic counts.

**Not tested on a router yet.** The two examples below come from the documents of the makers. Try them on one router of each model first,
outside your busy hours, and compare its totals with its interface counters. A change on a router belongs to the people who run it.

## What each router must do

| Setting | Value | Why |
|---|---|---|
| Format | NetFlow v9 to UDP 2055, or IPFIX to UDP 4739 | flo reads no NetFlow v5 and no sFlow |
| Metering | **Arriving traffic only**, on every routed interface, IPv4 and IPv6. The one exception is a router that measures [both directions on its LANs](#both-directions-on-the-lans) | Each packet passes a router once, and must count once |
| Sampling | **Off** | flo never multiplies what it was sent. Totals from samples are wrong, and flo says so |
| Byte and packet counters | 8 bytes, such as `counter bytes long` | One with 4 bytes begins again after 4.3 GB |
| Active timeout | 60 seconds | A page cannot be newer than this |
| Inactive timeout | 15 seconds | |
| Templates | Again every 60 seconds | flo cannot read a flow before its template |
| Sending address | A loopback that never changes, and one of its own for each router | flo knows a router by it. Two routers behind one address (NAT) are one router to flo |
| Clock | NTP | flo stores a flow at the time that the router says |
| Destination | The service address of flo | It moves along when flo moves to another server |
| Flow table | Large enough: new flows a second, times 15 seconds and the life of a flow | A flow that finds no room is never reported, and flo cannot see that |

## Cisco IOS XE

Flexible NetFlow, NetFlow v9. **Not tested on a router yet.** Put your own addresses and interfaces in it.

<!-- lines: example ios-xe -->
```text
flow record FLO-V4
 match ipv4 dscp
 match ipv4 protocol
 match ipv4 source address
 match ipv4 destination address
 match transport source-port
 match transport destination-port
 match interface input
 match flow direction
 match routing vrf input
 collect interface output
 collect routing next-hop address ipv4
 collect transport tcp flags
 collect counter bytes long
 collect counter packets long
 collect timestamp absolute first
 collect timestamp absolute last
!
flow record FLO-V6
 match ipv6 dscp
 match ipv6 protocol
 match ipv6 source address
 match ipv6 destination address
 match transport source-port
 match transport destination-port
 match interface input
 match flow direction
 match routing vrf input
 collect interface output
 collect routing next-hop address ipv6
 collect transport tcp flags
 collect counter bytes long
 collect counter packets long
 collect timestamp absolute first
 collect timestamp absolute last
!
flow exporter FLO
 destination 192.0.2.10
 source Loopback0
 transport udp 2055
 export-protocol netflow-v9
 template data timeout 60
 option interface-table timeout 300
 option vrf-table timeout 300
!
flow monitor FLO-V4
 exporter FLO
 cache timeout active 60
 cache timeout inactive 15
 cache entries 250000
 record FLO-V4
!
flow monitor FLO-V6
 exporter FLO
 cache timeout active 60
 cache timeout inactive 15
 cache entries 100000
 record FLO-V6
!
interface GigabitEthernet0/0/0
 ip flow monitor FLO-V4 input
 ipv6 flow monitor FLO-V6 input
```

The last three lines go on **every** routed interface, and never with `output`, but for [the form with both directions on the LANs](#both-directions-on-the-lans). On a router with NBAR, `collect application name` in both records and
`option application-table timeout 300` in the exporter also give the application.

Look at it on the router:

<!-- lines: look ios-xe -->
```text
show flow interface GigabitEthernet0/0/0
show flow exporter FLO statistics
show flow monitor FLO-V4 cache
show flow monitor FLO-V4 statistics
show flow monitor FLO-V6 statistics
```

The first one names the monitors of an interface. It must have one for IPv4 and one for IPv6, and each of them once. The last two say how many entries
each flow table has now, and how many it can hold. When it is nearly full, or flows were not added, make `cache entries` larger.

## Junos (MX, inline flow monitoring)

IPFIX. **Not tested on a router yet.** Another family of routers needs other lines.

<!-- lines: example junos -->
```text
set services flow-monitoring version-ipfix template FLO-V4 flow-active-timeout 60
set services flow-monitoring version-ipfix template FLO-V4 flow-inactive-timeout 15
set services flow-monitoring version-ipfix template FLO-V4 template-refresh-rate seconds 60
set services flow-monitoring version-ipfix template FLO-V4 option-refresh-rate seconds 60
set services flow-monitoring version-ipfix template FLO-V4 ipv4-template
set services flow-monitoring version-ipfix template FLO-V6 flow-active-timeout 60
set services flow-monitoring version-ipfix template FLO-V6 flow-inactive-timeout 15
set services flow-monitoring version-ipfix template FLO-V6 template-refresh-rate seconds 60
set services flow-monitoring version-ipfix template FLO-V6 option-refresh-rate seconds 60
set services flow-monitoring version-ipfix template FLO-V6 ipv6-template

set forwarding-options sampling instance FLO input rate 1
set forwarding-options sampling instance FLO family inet output flow-server 192.0.2.10 port 4739
set forwarding-options sampling instance FLO family inet output flow-server 192.0.2.10 version-ipfix template FLO-V4
set forwarding-options sampling instance FLO family inet output inline-jflow source-address 198.51.100.1
set forwarding-options sampling instance FLO family inet6 output flow-server 192.0.2.10 port 4739
set forwarding-options sampling instance FLO family inet6 output flow-server 192.0.2.10 version-ipfix template FLO-V6
set forwarding-options sampling instance FLO family inet6 output inline-jflow source-address 198.51.100.1

set chassis fpc 0 sampling-instance FLO
set interfaces ge-0/0/0 unit 0 family inet sampling input
set interfaces ge-0/0/0 unit 0 family inet6 sampling input
```

- `input rate 1` means every packet. Without it, Junos takes samples.
- The two last lines go on every routed interface, and never with `output`.
- The flow table of a line card is small as shipped. `set chassis fpc 0 inline-services flow-table-size` makes it larger, and **the line card
  may start again when you commit that**. Do it in a maintenance window.

Look at it on the router:

<!-- lines: look junos -->
```text
show configuration interfaces ge-0/0/0 | display set | match sampling
show services accounting flow inline-jflow fpc-slot 0
show services accounting errors inline-jflow fpc-slot 0
```

The first one must show `family inet` and `family inet6`, each with `sampling input`.

**How such a router reports.** This comes from the documents of Juniper and from reports of users. **Nobody has tried it with flo on a router yet:** [Phase 0](../PHASE-0.md)
says what to look at first.

- **Each record of a long flow has the start of the whole flow,** and the bytes since the last record. flo learns that from the first records, and puts the bytes into the time
  since the last one. There is nothing to set. The first three minutes of such a router can say that they are incomplete.
- **A long flow is reported with the next full minute after the active timeout.** So its first record can come after two minutes. That is no wrong timeout.
- **A line card with several chips counts a flow on each of them.** One flow can be there twice at the same time, each part with its own bytes. They are not sent twice: flo adds
  them up.
- **After a restart of flod,** the last record of a flow that ends in the next minute can stand some seconds beside its right time.

## What flo says when a router sends something else

flo does not repair what a router sends. It stores the records, takes the coverage of the router down for the minutes in which that is so, and names the setting on the page of the
router as **Setting to change**: once for each case, and again when it comes back after a day. A total that such a router touches says that it is incomplete.

| The router | What flo does | What to change |
|---|---|---|
| Leaves out an address, or sends only a prefix | It cannot store the records. They count as missing | Send the full source and destination address |
| Leaves out the input interface, the bytes, the packets, the start or the end | It stores the records and counts none | Send all of them |
| Sends the input interface 0 in most records of a minute | The same, for that minute | Send the interface that the traffic arrived on |
| Also reports traffic as it leaves, and no interface asks for that | It stores these records and counts none. **Measured when leaving too** | Take the monitor with `output` away, or use [the form for both directions](#both-directions-on-the-lans) |
| Reports what comes in by an interface at the wrong end only | That traffic counts nowhere, and the coverage is 0 after ten minutes. **Not measured where it counts** | Measure it as it arrives, or say in flo that it is measured where it leaves |
| Has no `output` on any LAN, and a line that is measured where its traffic leaves | All that the Internet answers there counts nowhere. After ten minutes in which 20 records or more went out by the line, the coverage of these minutes is 0, and each answer says what is missing | Add `output` on each LAN |
| Has no `output` on one LAN of several there | It names the LAN after ten minutes, as **Not measured when leaving** and in each answer about the site. The coverage does not show it, because nobody knows how much is missing | Add `output` on that LAN |
| Has a monitor with `input` on an interface that is measured where its traffic leaves | It leaves these records out, and names the interface: **Measured on arrival too** | Take that monitor away |
| Does not say in the records with `output` where an answer of the Internet came in, or says 0 | Such a record counts nowhere. The coverage falls by their part, however few they are | Add `match interface input` to the flow record |
| Says 0 there for other traffic: out of the tunnel, from the router itself, or multicast | Nothing: it counts nowhere anyway, and the coverage stays | Nothing |
| Measures both directions, and does not say which one a record is of | The totals are wrong. It says that alone, and nothing about the monitors | Add `match flow direction` to the flow record |
| Has a 4-byte counter, and a flow with more than 466,000 packets | That record does not count: with packets of 9,216 bytes, the counter can have begun again | Use 8-byte counters |
| Says an amount that cannot be, such as 18 exabytes in 3 packets | That record is stored, and is in no sum | Look for a newer version of its software |
| Puts both ways of a conversation in one record | It counts the way out. The way back is missing | Send a record for each way |
| Takes samples, and says the rate | The coverage is 1 divided by the rate | Turn sampling off |
| Names a sampler, and does not say the rate of that one | The coverage is 0: nobody knows what is missing | Turn sampling off |
| Has an active timeout above 60 seconds | A period is incomplete until its long transfers are reported, and the time before a gap too | Set 60 seconds |
| Adds up the bytes of a long flow from record to record | The coverage is 0. flo knows it after 40 such records over five minutes or more, and then says it of the minutes before too, up to 12 of them | Send the bytes since the last record |
| Has a clock that jumps by more than 5 seconds, such as when NTP corrects it | The coverage of some minutes around it is 0: nobody knows the times of the flows that began before. The event is **Clock changed** | Set NTP. Nothing more when it was the first time |
| Shares its address with another router | The coverage is 0. flo sees it in NetFlow v9 only: an IPFIX packet does not say when the router started | Give each router an address of its own |

Three things need no change:

- **A flow that comes twice counts once,** from two exporters or two monitors with the same settings. flo names it as **Sent twice**. Remove one of the two.
  **Two monitors with different timeouts count twice, and flo cannot see that:** their records differ, as the parts of one flow from two chips do. Have one monitor on each
  interface, and look for a second one in the settings of the router.
- **A long flow that names its first start in each record,** as the standard allows. flo begins each record where the one before ended.
- **A clock that is wrong by more than 5 seconds.** flo corrects the times and names the router. Set NTP all the same.

## Both directions on the LANs

**Try it on one router first, and look which input interface its records with `output` name for traffic that came out of the tunnel.** If it is the line to the Internet, or 0, do not use this
form. No router has been tested yet.

Use this form where a monitor on the tunnel or on the line to the Internet is of no use. One case is a site whose tunnel to the data centers
carries several VRFs with MPLS labels: there NetFlow on the tunnel sees labels, and not the packets of people.

The router then measures on its LANs only, in both directions:

```text
interface GigabitEthernet0/0/1
 description Users
 ip flow monitor FLO-V4 input
 ip flow monitor FLO-V4 output
 ipv6 flow monitor FLO-V6 input
 ipv6 flow monitor FLO-V6 output
```

1. **Put these lines on every LAN,** also on one for printers or cameras. A LAN without `output` loses all that comes to it from the tunnel and from the Internet.
2. **Put no monitor on the tunnel and none on the line.**
3. **Use the flow records from above.** They have `match interface input` and `match flow direction`. Without the first one, flo cannot tell where traffic came in. It counts none of what the
   Internet answers then, and the coverage falls by that part.
   **Without the second one, a record of leaving traffic looks like one of arriving traffic, and the totals are wrong, in one way or the other.**
4. **Give each interface its role,** as for every router. The LANs are `hosts`, the tunnel is `tunnel`, and the line is `firewall`.
5. **Say in flo that the tunnel and the line are measured where their traffic leaves:** Admin, Interfaces, "What arrives there is measured". Or write `leaving` in the column
   `measured` of `interfaces.csv`. Leave the LANs as they are.
6. **Count the past again** if you want it: "Count stored flows again too", in the same form.

| Traffic | The router reports it | It counts |
|---|---|---|
| A person sends, to any place | As it arrives on the LAN | Yes |
| The Internet answers over the line of the site | As it leaves by the LAN | Yes |
| The data center answers through the tunnel | As it leaves by the LAN | No, it is kept: it has counted at the data center |
| One LAN sends to the other one | At both | Once, as it arrives |

**`input` on every interface is better wherever it works.** It measures all that comes in, it needs half as many entries in the flow table, and multicast counts too. In the form
for both directions, these are in no total:

- **what comes in by the line, or from a cloud security service, and does not leave by a LAN with `output`,** such as remote people who go on to the data center;
- **multicast that comes in there.** It can leave by several LANs, with a record for each, and flo cannot tell how many that are.

**Let flo read the counters of the line** at such a site, by SNMP or from vakr. No record has the encrypted packets of the tunnel, which fill the line too. So the counters are much
higher than the flows on the page of the line, and from the flows alone the circuit looks emptier than it is.

**Look at two things on the first router,** in `show flow monitor FLO-V4 cache`, at traffic that came from the data center:

- **Its input interface must be the tunnel.** When it is 0, no total is wrong, because this traffic has counted at the data center. But the page of the router then lacks it, and the answers of the
  Internet on the line may have 0 too: these count nowhere. **When it is the line,** traffic of the Internet that comes through the data center counts there and here again.
- **Its destination can be the address of the person or the public one of the router.** Both count for the site when the public one [has a range](#a-site-with-several-ways-out). Only the first one
  shows the person.

**The staff can look at the router itself:**

```text
show flow monitor FLO-V4 cache sort highest counter bytes long top 10
```

Some versions of IOS XE have no `sort`.

**Do your people want to see leaving traffic where flo needs only `input`?** Give them a second monitor without an exporter. It sends nothing to flo:

```text
flow monitor LOCAL-V4
 cache timeout active 60
 cache timeout inactive 15
 cache entries 50000
 record FLO-V4
!
interface GigabitEthernet0/0/1
 ip flow monitor LOCAL-V4 output
```

## What First week tells you to type

**Admin, First week checks each new router for 7 days.** Each check says Good, Fix or Not known. Where the router must change, the page shows the lines
below, for IOS XE and for Junos. `flo routers check NAME` prints the same.

- **Put your own names and interfaces in them.** Nobody has tried these lines on a router yet.
- **flo has too few bytes of an interface:** the page has the lines to look at the router, and then those of
  [a monitor for arriving traffic](#a-monitor-for-arriving-traffic). The first ones say which monitor is missing, and the others put it there.
- **A missing field:** the page picks its lines out of the flow records [above](#cisco-ios-xe). IOS XE can refuse to change a record that a monitor
  uses. Then take the monitor off its interfaces first, and put it back afterward.

### Timeouts

Both timeouts, for IPv4 and IPv6.

IOS XE:

<!-- lines: timeouts ios-xe -->
```text
flow monitor FLO-V4
 cache timeout active 60
 cache timeout inactive 15
flow monitor FLO-V6
 cache timeout active 60
 cache timeout inactive 15
```

Junos:

<!-- lines: timeouts junos -->
```text
set services flow-monitoring version-ipfix template FLO-V4 flow-active-timeout 60
set services flow-monitoring version-ipfix template FLO-V4 flow-inactive-timeout 15
set services flow-monitoring version-ipfix template FLO-V6 flow-active-timeout 60
set services flow-monitoring version-ipfix template FLO-V6 flow-inactive-timeout 15
```

### Clock

Take the time server of your network.

IOS XE:

<!-- lines: clock ios-xe -->
```text
ntp server 192.0.2.53
```

Junos:

<!-- lines: clock junos -->
```text
set system ntp server 192.0.2.53
```

### Sampling

On IOS XE, `SAMPLER` stands for the name in your settings. Take that line away, and put the monitor back without it.

IOS XE:

<!-- lines: sampling ios-xe -->
```text
interface GigabitEthernet0/0/0
 no ip flow monitor FLO-V4 sampler SAMPLER input
 no ipv6 flow monitor FLO-V6 sampler SAMPLER input
 ip flow monitor FLO-V4 input
 ipv6 flow monitor FLO-V6 input
```

Junos:

<!-- lines: sampling junos -->
```text
set forwarding-options sampling instance FLO input rate 1
```

### A monitor for arriving traffic

On every routed interface.

IOS XE:

<!-- lines: input ios-xe -->
```text
interface GigabitEthernet0/0/0
 ip flow monitor FLO-V4 input
 ipv6 flow monitor FLO-V6 input
```

Junos:

<!-- lines: input junos -->
```text
set interfaces ge-0/0/0 unit 0 family inet sampling input
set interfaces ge-0/0/0 unit 0 family inet6 sampling input
```

### A monitor for leaving traffic

Only on a LAN, where the router measures [both directions on its LANs](#both-directions-on-the-lans).

IOS XE:

<!-- lines: output ios-xe -->
```text
interface GigabitEthernet0/0/1
 ip flow monitor FLO-V4 output
 ipv6 flow monitor FLO-V6 output
```

Junos:

<!-- lines: output junos -->
```text
set interfaces ge-0/0/1 unit 0 family inet sampling output
set interfaces ge-0/0/1 unit 0 family inet6 sampling output
```

### No monitor for leaving traffic

On each interface that has one, unless the router measures both directions on its LANs.

IOS XE:

<!-- lines: no-output ios-xe -->
```text
interface GigabitEthernet0/0/0
 no ip flow monitor FLO-V4 output
 no ipv6 flow monitor FLO-V6 output
```

Junos:

<!-- lines: no-output junos -->
```text
delete interfaces ge-0/0/0 unit 0 family inet sampling output
delete interfaces ge-0/0/0 unit 0 family inet6 sampling output
```

### No monitor for arriving traffic

On an interface that flo is told to measure where its traffic leaves.

IOS XE:

<!-- lines: no-input ios-xe -->
```text
interface GigabitEthernet0/0/0
 no ip flow monitor FLO-V4 input
 no ipv6 flow monitor FLO-V6 input
```

Junos:

<!-- lines: no-input junos -->
```text
delete interfaces ge-0/0/0 unit 0 family inet sampling input
delete interfaces ge-0/0/0 unit 0 family inet6 sampling input
```

## Accept a router

1. `sudo flo doctor` says whether packets come, also from a router that flo does not know yet. When none come, look at each firewall on the way: UDP, from the loopback of the router to flo.
2. The router waits on the page Routers, or in `sudo flo routers list --waiting`. flo keeps none of its flows yet.
3. An admin accepts it, and gives it a name and a site. Its flows count from then on. Flows from before are not there.
4. Look at Admin, First week, or type `sudo flo routers check s01-wan-r01`. Its exit status is 1 while something is to fix.

You can also import a list first, `routers.csv`. Then each router is accepted when it begins to send:

```csv
name,address,site,position,interfaces_from
s01-wan-r01,198.51.100.1,S01,site-edge,snmp
```

`address` is the one that the router sends from. `interfaces_from` says where flo learns the names of the interfaces: `vakr`, `snmp`, `router` or `csv`.

**For `snmp`, flo needs a credential first:** an admin adds one on the page Admin, SNMP credentials. Without one, the interfaces have only their numbers, and flo
suggests no roles. `sudo flo doctor` says when it is missing. `sudo flo routers discover s01-wan-r01` asks the router at once.

## Give each interface a role

**Until an interface has a role, its traffic does not count.** Data quality lists such interfaces with their volume. The role says what is on the far side:

| Role | On the far side | Traffic that arrives |
|---|---|---|
| `hosts` | People or servers | Counts |
| `cloud` | A cloud network | Counts |
| `firewall` | The Internet firewall, seen from inside. Also a site's own line to the Internet | Counts when it comes from outside the enterprise, or from [a site behind this firewall](#a-dmz-or-a-vpn-behind-the-firewall) |
| `wan` | The WAN | Is kept, and counted elsewhere |
| `router` | Another router of the enterprise | The same |
| `tunnel` | The far end of a tunnel that this router ends | The same |
| `outside` | The Internet, seen from outside the firewall | Only in the outside totals |
| `unused` | Nothing | Is kept, and reported |

**flo proposes where an interface is measured,** when the flow records of the past hour show that the router does it in another way than flo is told. An
admin confirms it on First week, on the page of the router, or under Admin, Interfaces. flo changes nothing by itself. It never proposes "Where it leaves" for
an interface with the role `hosts` or `cloud`: give that one a monitor with `input`. One with the role `unused` gets no proposal, because it is in no total either way.

Three mistakes make totals wrong:

- **A site edge with a core behind it:** its interface to the core has the role `router`, and not `hosts`. Else all traffic of the site counts twice.
- **An Internet edge router:** every interface has the role `outside`, also the one to the firewall.
- **A site with two routers:** flo needs the addresses of their interfaces with the role `hosts` or `cloud`. Else traffic that one router passes to the other over the
  same network counts twice. Give all of them: IPv4, IPv6, link-local (`fe80::1`), and those that both routers share (HSRP, VRRP). They come from vakr or from SNMP. **With
  `interfaces_from` = `router` they do not come,** because a router does not send them: put them in the column `addresses` of `interfaces.csv`. Data quality says where they
  are missing.

### A site with several ways out

One router can carry the WAN and the Internet at once. That is no problem, because each interface has a role of its own:

| Interface | Role | Why |
|---|---|---|
| The user LAN | `hosts` | All that people send counts here, whichever way it leaves |
| A tunnel to your own network, such as IPsec to a data center | `tunnel` | What arrives has counted where it entered |
| A tunnel to a cloud security service, such as Cloudflare, Zscaler or Prisma Access | `firewall`, and not `tunnel` | The answers of the Internet enter your network here |
| The line to the Internet, with NAT on the router | `firewall` | The same |

- **flo suggests `tunnel` for each interface with a name such as `Tunnel1`.** Change it for a cloud security service, or what people there get from the Internet counts nowhere.
- **Give the far end of each tunnel a range,** with the scope `registered-no-nat` and a site. Else its encrypted packets count too, beside what is in them.
- **Give the public address of the router a range** of the same kind, with the site. Answers on this line can carry that address and not that of the person: then they count for the site, and for no single host.
- **Does the router measure only its LANs, in both directions?** Then say of each tunnel and of the line that they are [measured where their traffic leaves](#both-directions-on-the-lans). The roles stay the same.
- **The outside totals do not have this traffic.** They come from Internet edge routers only, whose interfaces all have the role `outside`.

- **People who come in through such a service,** such as with its client on a laptop, arrive on that tunnel with an address of yours. Make them a site, such as
  "Remote East", with their pool of addresses, and say that it lies behind the site of this router. Else what they send counts nowhere.

### A DMZ or a VPN behind the firewall

Traffic of a DMZ, and of people on a VPN that ends at the firewall, arrives on the interface with the role `firewall`, with an address of yours. The role
alone does not count it, because the firewall also turns back traffic that has counted already. So say which networks lie there:

1. **Give the interface at the firewall the role `firewall`,** on the router inside of it. Until a router of the gateway has one, nothing counts what these sites send, and
   each total says so.
2. **Make a site for each network,** such as `DMZ-EAST` and `VPN-EAST`. People on a VPN are the kind `field`, and servers in a DMZ `data-center`. Say in the same form
   whose firewall it lies behind: "DMZ or VPN at the firewall of", under Admin, Places. Leave that empty for every ordinary site, however it reaches the Internet. Or use the column `behind` of [`sites.csv`](organizations.md#a-dmz-and-a-vpn).
3. **Give each site its address ranges,** in IPv4 and IPv6.
4. **Count the past again,** when all of this is there, and if you want it: "Count stored flows again too" in the form of the site, or
   `sudo flo site rebuild DMZ-EAST --from 2026-12-14 --to 2026-12-15 --reason "Behind DC1"`. Stored flows of its addresses get this site too.
5. **Look at Data quality.** What still comes from a firewall and does not count is there, with the reason.

- **The traffic of such a site counts only as it arrives from the firewall.** On `hosts` and `cloud` it does not count, also at a router inside the DMZ: both see the same
  packet. So what never crosses the firewall is in no total, such as traffic between two networks of one DMZ.
- **Where a router or an interface of its own sees all traffic of a DMZ or a VPN,** use the role `hosts` there, and leave the site without a firewall. Never both.
- **One pool can come in at several gateways,** such as people who take the nearest one. Name each of these firewalls at the site of the pool, 8 at most. What comes in
  at a firewall that is not named does not count: Data quality names it, under "Counted once".
- **A site with routers of its own can have a VPN to a firewall too.** What comes in by it counts nowhere, and "Counted once" says so. Give these addresses a site of their
  own, and say that it lies behind that firewall. Do not say so of the first site: then its own routers would count nothing.
- **Give the public addresses of servers in a DMZ the site of the DMZ,** and not that of the data center. Else what a pool with several gateways sends to them from another
  gateway counts nowhere: flo waits for a firewall to turn it back, and none does.
- **When a DMZ really moves to another data center, make a new site for it.** flo keeps no date of the gateway. If you change it at the old site and then count the past
  again, the older flows are in no total: they came from the other firewall. To correct a mistake, change it and count again.
- **What the firewall handles alone, no router sees:** a DMZ and the Internet, or a person on the VPN who goes on to the Internet from the firewall. That is in the
  outside totals.

[Counting](../design/counting.md) has the whole rule. The names of the interfaces come from vakr, from SNMP, from the router or from a CSV: `interfaces_from`
says it for each router.

### Data centers with one network of servers, or a cloud between them

A packet can cross the server network of a second data center, or a cloud, after it has counted. There it arrives on an interface with the role `hosts` or `cloud`
once more. That role counts every source, so the packet counts twice. Say then which sites' traffic enters there:

1. **At each hub, on the interface to the shared server network,** name under "Traffic enters here from" each data center that has servers on
   that network, also the one of the router itself: DC1, DC2 and DC3 at all three hubs.
2. **At each cloud edge router, on the interface to the cloud,** name the site of that cloud only.
3. **Give these interfaces all their addresses,** in IPv4 and IPv6, also the link-local ones. A hub that hands a packet on to the next hub knows by them that the next one counts it.
4. **Count the past again,** if you want it. Choose these interfaces in the list under Admin, Interfaces, and press "Give a role". Leave the role as it is, and tick
   "Count stored flows again too". Under From, give the day on which the double count began.
5. **Look at "Counted once" on Data quality** an hour later. flo checks a sample of each hour. It names an interface that still counts something twice, and a source that
   counts nowhere now, and says what mends it.

- **As a file:** the column `only_sites` of `interfaces.csv` has the codes of the sites, with a space between them, such as `DC1 DC2 DC3`.
- **What comes from any other site does not count there.** It must count where it entered. An address that no range covers counts nowhere there: give it a range
  first. A private one is under "Unknown traffic", and a public one under "Counted once".
- **Nothing changes until you name a site.** Leave each ordinary interface with "Any source".
- **Counting the past again reaches further than the interfaces that you choose.** flo also takes along the other routers of the same site, each interface that names
  sites, and each one that got another role before without a count. Else a packet could count twice, or nowhere.
- **When you take all these lists away, count the past again at all these interfaces at once,** as in step 4. flo no longer sees then which of them had a list.
- **One case stays:** a server sends a packet that leaves over the WAN, and then crosses the server network to a third data center. It counts twice, and no setting mends that.

### Guests and tenants in a VRF of their own

**Leave the flow monitor off their interfaces for now,** `input` and `output`. Their addresses can be the same as yours, and flo cannot tell them apart yet: their traffic
would count for the wrong site. Without a monitor it is in no total. The [roadmap](../ROADMAP.md) has the way out (F-17).

## Check the numbers

**First week does it for you, where flo reads the counters of an interface.** That needs a circuit on it, and SNMP or vakr. flo compares the last
whole hour that both have, and says Good from 90 to 102 percent. With less it names the interface, and shows what to type. A flow has no layer 2
headers, so flo adds 18 bytes for each packet, as on Ethernet. It has no traffic that the router itself sends. An admin can
change both numbers under Admin, Settings, Limits.

**Some counters leave out layer 2 too.** Junos does so by default, by the
[documents of Juniper](https://networkingdocs.hpe.com/documentation/us/en/software/junos/interfaces-ethernet/topics/topic-map/layer2-overhead-interface-statistics.html).
With the 18 bytes flo then has more than the interface counted. So where the flows fit without them, First week compares without them.

**Without counters, compare one day of one interface by hand,** in vakr or another tool. A larger gap means an interface without metering, a flow table
that is full, or lost packets. The page Data quality shows the last one.

**A tunnel fills its line too,** and no flow record has its encrypted packets. So First week says Not known for a WAN line of a router where a tunnel
ends.
