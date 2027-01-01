# Data quality

**Look here before you believe a number.** The headline says how much of the traffic flo has.

![Data quality of the demo network](pictures/quality.png)

| You see | It means | Do this |
|---|---|---|
| A site with a gap | Its router sent nothing for a time | Look at the router. Its flows of that time are gone |
| Was silent | The router sent nothing between the two times. At the end of the period it sends again | The same |
| A router that loses records | Packets are lost on the way, or here | Look at its line, then at **Admin, Collector health** |
| Not measured where it counts | Traffic comes in by an interface, and the router does not report it as the settings say. It counts nowhere | Tell an admin: a monitor is missing, or the setting "What arrives here is measured" is wrong |
| Not measured when leaving | A LAN reports what it sends, and nothing that comes to it from the tunnel and the Internet. When no LAN of a router does, its coverage is 0 | Add a monitor with `output` on that LAN |
| Measured on arrival too | A router reports the same traffic at both ends. flo counts it once | Take the monitor off that interface |
| Interfaces with no role | What arrives there is in no total | Set the role. The list begins with the busiest one |
| In no known range | An address of yours is in no range | Add the range |
| From a firewall, not counted | A DMZ or a VPN whose site does not say where it lies | Tell an admin: **Admin, Places**, "DMZ or VPN at the firewall of". A site can name several |
| The same, below **No fault** | The firewall sent this traffic back, and it has counted already | Nothing. Only a DMZ or a VPN behind that firewall needs a site of its own |
| Around its firewall, not counted | A site lies behind a firewall, and its traffic also reaches a router another way | If a router sees all of it, tell an admin to take the firewall away from the site. Else nothing |
| Counted once: twice | Traffic counts at a second router too, such as where it crosses the server network of another data center | An admin can confirm there what flo proposes, or read [how](../operations/routers.md#data-centers-with-one-network-of-servers-or-a-cloud-between-them) |
| Counted once: nowhere | Routers saw the traffic, and it is in no total. Often people come in at a gateway that their site does not name | The same |
| Without an application | No rule of an application matches. Other pages call this traffic Unclassified | Add a rule under **Definitions, Applications** |

**A flow counts once:** where it enters the network. Several routers see the same transfer, and flo
stores what each one saw. So never add up the numbers of routers.

**Counted once is a check on a sample.** Each hour flo looks at one in 64 conversations of the hour before, at every router that saw them. It changes nothing by itself.

**Every chart says how complete it is.** The note above it gives the share, and names the router that was
silent.
