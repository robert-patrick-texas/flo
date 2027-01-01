# VPN and partners

**flo sets the encrypted traffic of a VPN beside what comes out of it inside, and says whether the two fit** (D-81). When they do not, a gateway address is missing, a
router does not send, or a tunnel does not work as you think. The page VPN and partners stands under Insight.

## A connection has one inside and several tunnels

**A connection** is a VPN, a zero trust service or a partner. **Each tunnel** of it ends at a gateway or a connector of yours. Outside the firewall, the Internet
routers see the tunnel encrypted. Inside, flo sees the addresses that come out.

| Kind | Who is at the other end | What comes out inside | Such as |
|---|---|---|---|
| **People on a VPN** | Each person, at any address | A pool of yours | Cisco Secure Client, GlobalProtect |
| **Zero trust** | The cloud of the provider | An assigned pool, or the address of the connector | Cloudflare One, Zscaler, Prisma Access |
| **Partner** | The gateway of the partner | The addresses of the partner, or one that hides them | A site-to-site IPsec tunnel |

**What an admin types,** on the page, by the API or in a file:

| For | Field | What it holds |
|---|---|---|
| The connection | Name, kind | "VPN East", one of the three |
| | Inside | A site that lies behind the firewall (D-64, D-85), or ranges, as for a partner |
| | It hides addresses | Many people stand behind one address. flo then counts addresses, and not people |
| Each tunnel, 16 at most | Outside, here | The addresses of the gateway or connector |
| | Outside, other end | Addresses, ranges or a provider list. Empty: anybody, as for people on a VPN |
| | Ends at | The site of the gateway |
| | Use | Any, Main or Backup |

**flo refuses what cannot be right,** and says why:

- an outside address that is inside, or a partner whose ranges are yours
- an inside that lies behind no firewall: what comes out there counts nowhere, so there is nothing to compare
- two connections with the same inside: each would show all of it. Give the one connection two tunnels
- two tunnels that would take the same traffic: flo names the other one

There can be 200 connections.

## Two sides that nobody adds up

- **The inside counts as before,** and no total changes. A pool is a site behind the firewall and counts as enterprise. A partner counts as traffic with outside.
- **The outside is what the Internet routers saw** between the two outside ends. `flo-worker` counts it into `tunnel_5m` and `tunnel_1h`, in the same pass as the servers
  and [Host pairs](host-pairs.md#who-counts-and-when). They are kept as the summaries by the minute and by the hour.
- **The outside of a connection is the sum of its tunnels.** Only this sum is held against the inside, because a packet can go out by one tunnel and come back by
  another.
- **After a change the job `count-tunnels` counts the days that still have flow records again.** Until then the page says "Not counted yet".

**Each record belongs to one tunnel at most** (`internal/tunnels`): one that names the other end wins over one that takes anybody, and there the smaller range wins.

**A gateway can also do NAT for people inside.** For a tunnel that takes anybody, flo takes only records in which the gateway's own port is one of a tunnel: ESP, UDP 500,
4500, 4501 and 443, TCP 443, or a port that the admin adds. A connector dials out from any port, so there the other end tells it apart. When neither helps, flo says that
the outside is not known, and never guesses.

## When do the two sides fit?

Each packet inside becomes one outside, larger by what the encryption adds. **That is a range for each way of wrapping, and never one number:**

| Way | flo knows it by | Adds, as shipped |
|---|---|---|
| ESP | Protocol 50 | 54 to 77 bytes |
| ESP in UDP | UDP 4500, 4501 | 62 to 85 |
| Another tunnel in UDP | Any other UDP, such as 443, 2408, 51820 | 50 to 94 |
| TLS | TCP | 60 to 110 |

flo expects outside between the inside with the lowest and with the highest number, by the share of each way. They fit from 10 percent under the lower end to 25 percent
over the higher one. The ranges come from the headers. The two margins are estimates until real gateways are seen, and an admin can
[change all of them](first-week.md#limits-of-the-checks). IKE is in the tunnel too, as "control", and nothing is expected of it.

| flo says | When |
|---|---|
| **They fit** | The outside is in that range. flo shows the amount, the good range, and what it measured: "The tunnel adds 71 bytes to a packet on average: ESP in UDP" |
| **A part is missing outside** | It is less. A second gateway address, another port, or a router outside that does not send? |
| **More outside** | It is more. What the firewall handles alone crosses no router inside |
| **Not to be told apart** | A part is missing, and that address carries other traffic which can be this part |
| **Not measured** | A router was silent, outside or inside. Or no router outside sends at the site of a tunnel. Or flo knows one side only for a part of the period. Or its inside took too long to read |
| **Not counted yet** | `flo-worker` still counts the stored days |

**Missing data is never a fault of the tunnel.** Both sides always cover the same time, and the period ends where the outside is counted.

## What flo says of the tunnels

| flo sees | It says |
|---|---|
| The backup carries more than the main one, over the newest hour | "The backup carries the traffic, since 14:20". The day stands before the time when it is not today, or when the period is longer than a day |
| A tunnel without a packet for a day | "Silent since Dec 29. Would it work?" A tunnel at rest still sends a sign of life |
| In by one tunnel and out by another | "In by DC1, out by DC2". It is no fault, but a firewall that watches connections can drop such traffic |
| The pool also comes in at a site that its own site does not name | "Also comes in at DC4", with the traffic that does not count there |

## Rights

Everybody sees connections. Only admins add, change, delete and import them. The CSV kind `connections` has one row for each tunnel, and rows with one name are one
connection. `flo connections` and `flo connections show NAME` print the page. A site or a provider list that a connection names cannot be deleted.

## Known limits

- **What two people of one pool send to each other** counts once inside and goes through the tunnel twice. A pool with many such calls can look like more.
- **When a tunnel gets another address,** its older days stay as they were counted with the old one, and the page does not say so. That is right when the gateway moved,
  and wrong when somebody corrected a mistake.
- **Each connection with typed ranges costs questions of its own.** They get three quarters of `query.timeout`, all together. With many partners, a long period and many
  flows, flo cannot ask for all. The rest are "Not measured", and the page says to choose a shorter period.
- **Before the first packet of a tunnel, flo cannot always tell whether the tunnel was there.** Its connection is "Not measured" for a period that begins before that
  packet, before the last change of the connection and before the oldest flow record.
- **When `flo-worker` is away for longer than the flow records are kept,** nobody counts the outside of that time. When it is back, the outside is known from the oldest
  whole day of flow records on. The page no longer shows the older amounts, although the tables still have them.
 A provider that ends the connection itself, as a proxy does, sends other packets inside than outside. The two can then differ by more.
- **A server that is published at the address of a gateway, on the port 443,** looks like a tunnel that takes anybody. Give the two an address each, or the outside is too much.
- `silent`, `two-ways` and the other findings look at the newest hour or day, and not at the whole period.
- **DMVPN between your own sites is none of these:** both ends are inside. flo compares nothing there.

## What stays out

- Single people on a VPN: their address outside is not known to flo.
- Proxies (F-18), and the flow logs of the clouds (F-19).
