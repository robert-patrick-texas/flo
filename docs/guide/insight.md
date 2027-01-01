# Insight

**Each page under Insight answers one harder question.**

| Page | Answers |
|---|---|
| Internet and cloud | Which providers and networks outside do we use, from which site, and over which circuit? |
| Relationships | Which sites, regions, groups, organizations and hosts talk to each other? |
| Security | Which hosts do something unusual? Who had contact with a threat, and did the firewall stop it? |
| Capacity | How full is each circuit, and when will it be too small? |
| Path | Which routers carried the traffic between two ends, each way? |
| VPN and partners | Does the encrypted traffic of each VPN and partner carry what comes out of it? |
| Server | Who uses this server, what does it need to work, and what would an outage stop? |

What to know:

- **Traffic outside the firewall is the same traffic again.** flo shows it beside the view inside, and
  never adds the two.
- **Internet and cloud shows both sides of your public servers:** what came to the public address outside, and what reached the server inside. Say under
  [Definitions, Servers](definitions.md#servers) which address is public. One without NAT needs no second address.
- **Only operators and admins see threat and watched ranges.** The firewall has to block a threat. A watched range is allowed, and you
  want to know who has contact with it. For everybody else, such an address looks like any other.
- **Who talked to whom reaches back further than single connections.** Under **Relationships, Hosts**, choose a host. The list Host pairs has each
  host that it talked to, for 30 days as shipped. Click one to see what the two did, hour by hour. `flo pairs HOST` prints the same.
- **By which gateway does a site reach the Internet?** The panels Ways and Site by gateway on **Internet and cloud** say so. For more than two days,
  press **Show the ways** there first. The page of a host outside has both panels too. The answers can come back by another gateway. That is no fault, but
  a firewall can drop them.
- **Path shows the whole way first.** When traffic with the outside passed the firewalls of several sites, the panel **The way by each gateway** follows a moment later, last on
  the page. There each gateway has its share of the traffic and its own routers. `flo path S01 outside` prints them too.
- **VPN and partners never adds its two sides:** they are the same traffic, encrypted outside and plain inside. An admin says there which gateway
  belongs to which people. When the two do not fit, flo says what to look at.
- **A forecast says what it assumes.** It needs ten working days of
  flows, so two weeks at least, and more flows make it better.

**For one server,** open **Server** and type its address in the search box. Or click its name under **Definitions, Servers**: then the page is about all of its
addresses together.

A name on any page opens the page of that thing: a site, a router, an interface, an application, a
server or a host.

## Investigations

Pin a chart from its menu to keep it with notes and a ticket number. It opens again with the same
selection and the same time. Flow records go after some days, and the page says so when a chart can
no longer show them. The graph of hosts, and the charts of one circuit over time and when it will be
full, cannot be pinned yet.
