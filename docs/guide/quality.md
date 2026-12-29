# Data quality

**Look here before you believe a number.** The headline says how much of the traffic flo has.

![Data quality of the demo network](pictures/quality.png)

| You see | It means | Do this |
|---|---|---|
| A site with a gap | Its router sent nothing for a time | Look at the router. Its flows of that time are gone |
| A router that loses records | Packets are lost on the way, or here | Look at its line, then at **Admin, Collector health** |
| Interfaces with no role | What arrives there may count nowhere | Set the role. The list begins with the busiest one |
| Unknown ranges | An address of yours is in no range | Add the range |
| From a firewall, not counted | A DMZ or a VPN whose site does not say where it lies, or traffic that the firewall sent back | Tell an admin: **Admin, Places**, "Behind the firewall of". What was sent back has counted already |
| Around its firewall, not counted | A site lies behind a firewall, and its traffic also reaches a router another way | If a router sees all of it, tell an admin to take the firewall away from the site. Else nothing |
| No category | No rule fits | Add a rule under **Definitions, Applications** |

**A flow counts once:** where it enters the network. Several routers see the same transfer, and flo
stores what each one saw. So never add up the numbers of routers.

**Every chart says how complete it is.** The note above it gives the share, and names the router that was
silent.
