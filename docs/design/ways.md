# Several ways in and out

**An enterprise can have several places where traffic comes in and goes out:** gateways and connectors for people, cloud edges, and data centers whose server
networks are joined. The two directions can take different ways, by design. This page says how each packet still counts once, how flo checks that, and how it shows the
ways to outside.

## What holds without a setting

flo counts each packet once, where it enters. So it does not matter by which firewall a packet leaves, by which one the answer comes in, or how many data centers it
crosses, as long as the links between them have the role `wan` or `router`. The Internet and partners count at every firewall.

**Two cases need a setting,** or the total is wrong:

| Case | Without the setting | The setting |
|---|---|---|
| One pool behind several gateways, such as people who come in at the nearest one | It counts at one gateway. The rest is in no total | The site lies [behind several firewalls](#the-rule-in-three-parts) (D-85) |
| Traffic that has counted comes in again on a server network or from a cloud, on its way to another data center | It counts twice | The interface [names the sites](#the-rule-in-three-parts) whose traffic enters there (D-86) |

**Nothing changes until an admin sets one of them.** A network without them gets the same marks as before, record by record.

## The rule in three parts

It needs the record and the settings alone. So counting the past again gives the same as a new record.

1. **A site can lie behind several firewalls,** 8 at most. What it sends counts where it arrives from any of them. One exception: a packet for a public address that
   another firewall of the same list translates does not count yet. That firewall turns it back, and there it counts.
2. **An interface with the role `hosts` or `cloud` can count only sources at sites that an admin names,** 50 at most. Every other source is kept there. It must count
   where it entered. An address without a range counts nowhere, and Data quality says so.
3. **The next router counts it,** when the record goes on to an address of such an interface of another router, at any site, when that interface takes this source, and
   when the record leaves by an interface with the same role.

[flows.md](../../contract/flows.md) has the cases 28 to 38. The rule stands once in `internal/counting`, in Go and in SQL, and a test holds the two together.

**Tried on a million packets** through made-up networks with several gateways, joined server networks and a cloud between data centers (`internal/counting/madeup`):
99.14 percent count once, 0.86 percent twice, and none nowhere.

- **What is left:** a packet of a server that enters, leaves over the WAN, and then crosses the server network to a third data center. It counts twice, and no setting
  mends that. flo names it.
- **Give the public addresses of servers in a DMZ the site of the DMZ,** and not that of the data center. Else what a pool sends to them from another gateway counts
  nowhere.
- **Coverage:** what a site sends is complete only when every router reports where it can enter: all of its gateways, and each interface that names it.

[Routers](../operations/routers.md) says how to set both.

## Counted once: flo checks itself

**Each hour flo looks at one in 64 conversations of the last whole hour,** at every router that saw them (D-87). The panel Counted once on Data quality shows what it
found, and [First week](first-week.md) has it as a check.

| Finding | flo saw | Not a finding |
|---|---|---|
| **Twice** | Two routers counted the same packets, at the same time and with nearly the same number | Two routers that share the load: they have different numbers |
| **Nowhere** | Routers saw a conversation, and nobody counted it | Tunnels, and what a router sends itself |

- **Each finding says how much, and what mends it,** such as "Let it count only DC1, DC2 and DC3". An admin confirms the change on the spot, and says whether stored
  flows count again too. flo changes nothing by itself.
- **flo proposes no change that would take traffic out of the totals.** Where addresses have no range, it asks for the range first.
- **It costs one question an hour,** 10 minutes after the hour, and no page waits for it.

## By which gateway: the field Gateway

**flo shows by which gateway traffic with outside leaves and comes back** (D-88), each direction by itself. A gateway is the site whose firewall the traffic passed, such as a
data center. A field site with a line of its own is one too.

- **Out** is where the traffic left: a stored record of the same conversation that leaves by an interface with the role `firewall`. **In** is where it came in and
  counted.
- **The rows add up to the total,** out and in apart. "Not seen" is the rest: no router at a firewall saw it. A packet that passes two firewalls stands at the first
  one that it leaves by.
- **It is a field to group by,** alone or with a site: `flo top gateways` and `flo top sites,gateways`.

**Where it shows:**

- **Ways** has a row for each gateway, with out, in, its sites and hosts, and the addresses that the outside sees. It stands on the page of a host outside, on Internet
  and cloud, and in Explore for a selection with an outside end.
- **Site by gateway** stands below it. It says where the answers of a site come in by a gateway that the site sent almost nothing by (from 10 percent on), where two
  gateways share the traffic, and when a site changed its gateway. Where two thirds of one direction go by one gateway, and two thirds of the other by another one,
  it says "Mostly out by DC1, in by DC2". That has no mark: one large upload and one large download do the same.
- **Path** shows the whole way first. Where traffic with the outside passed the firewalls of several sites, the way by each gateway follows, with its share. That is a second
  question (D-89), because it reads each flow record once more. It is asked after the first answer and about the same minutes, so the numbers belong together.

**Ways and Site by gateway read each flow record.** For a period longer than today and yesterday they wait for a click, unless the selection is about single addresses.

## Known limits

- A source that sent something to a translated address of another gateway is held back by the check for all conversations from that port.
- A conversation that lasts past the hour is not judged for "twice". A shorter one on the same way shows the same fault.
- Which of two firewalls came first goes by the start of the records. When the clocks of two routers differ by more than the time between them, the wrong one gets the
  traffic. This matters only for packets that pass two firewalls.
- When a gateway saw only a part of a conversation, Path does not show the rest as Not seen. The field Gateway does.
- A router can report a flow of these minutes between the two answers of Path. Then only the second one has it, and the gateways add up to a little more than the way.
- With NAT the answer comes back to the gateway that translated. So two ways for one conversation show mostly with IPv6, and with addresses that pass without NAT.
