# Insight

**Each page under Insight answers one harder question.**

| Page | Answers |
|---|---|
| Internet and cloud | Which providers and networks outside do we use, from where, and over which circuit? |
| Relationships | Which sites, groups and organizations talk to each other? |
| Security | Who had contact with a threat address, did the block work, and who does something unusual? |
| Capacity | Which circuit is too small, and when will the next one be? |
| Path | Which routers carried this conversation, each way? |
| Server | Who uses this server, what does it need to work, and what would an outage stop? |

Four things to know:

- **Traffic outside the firewall is the same traffic again.** flo shows it beside the view inside, and
  never adds the two.
- **Internet and cloud shows both sides of your public servers:** what came to the public address outside, and what reached the server inside. Say under
  [Definitions, Servers](definitions.md#servers) which address is public. One without NAT needs no second address.
- **Only operators and admins see threat and watched ranges.** For everybody else, such an address looks
  like any other.
- **A forecast says what it assumes.** It needs ten working days of
  flows, so two weeks at least, and more flows make it better.

**For one server,** open **Server** and type its address in the search box. Or click its name under **Definitions, Servers**: then the page is about all of its
addresses together. The headline says how many hosts
at how many sites used it. Below stands how much traffic an outage would stop: what others did with the
server, and what it began itself.

A name on any page opens the page of that thing: a site, a router, an interface, an application, a
server or a host.

## Investigations

Pin a chart from its menu to keep it with notes and a ticket number. It opens again with the same
selection and the same time. Flow records go after some days, and the page says so when a chart can
no longer show them. The graph of hosts, and the charts of one circuit over time and when it will be
full, cannot be pinned yet.
