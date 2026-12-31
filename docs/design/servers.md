# Enterprise servers

**A server is a name for addresses and ports inside the enterprise,** such as "Payroll". flo shows the traffic of each server by that name, for as long as the
summaries go back. The page Servers stands under Definitions ([guide](../guide/definitions.md#servers)).

## What a server is

| Part | What it holds |
|---|---|
| Name | "Payroll". No two servers have the same one: "Web shop" and "web-shop" are one name. In a search: `server:payroll` |
| Entries | One address or range each, IPv4 or IPv6. If wanted a protocol, and with it ports: `443` or `8000-8100` |
| Public | For each entry: **No,** **At this address** (no NAT), or **At another address** (NAT), with that address and port |
| Since and Until | From when to when its entries hold. Empty: always. An operator ends a server with Until |
| Note, source | A text. Where it comes from: `flo`, `csv` or `palo-alto`. With `flo` stands who changed it last |

- **An entry with "At another address" is a published server.** Those have a table of their own, `published_server`, and each belongs to the server with its name.
  When an import brings one and there is no such server, flo makes it. Nothing is copied: when a public address ends, its entry ends.
- **A server that only a public address made goes by itself** when it has no public address and no entry left, and nothing names it.
- **What flo knows of an address is never typed here:** site, organization, label, function, tags, class and host name come from the address data, so they change
  with the range.
- **Limits:** 5,000 servers and 20,000 entries in all, 5,000 entries in one server, 50 ports or ranges of ports in one entry. Above that flo refuses only a change
  that adds something: ending a server always works.
- **A number of a server is never used again,** because the flow database still has its traffic. The update that brought servers sets the first number by the
  clock. After a restore `numbers.Raise` moves it above those in use ([rule](../../contract/README.md#numbers-after-a-restore)).

## Public servers, with NAT and without

**It is set for each address and not for the server,** because one server is often both: IPv4 behind NAT, IPv6 without.

| Public | Example | How flo joins the two sides of the firewall |
|---|---|---|
| No | `198.51.100.20` | It should not be reached from the Internet |
| At this address | `2001:db8:d001:1::20`, or an IPv4 address that passes without NAT | The same address and port outside and inside |
| At another address | `198.51.100.20 8443` is `203.0.113.80 443` | By the public address |

- **Traffic counts once in all three cases,** where it enters inside the firewall. What the Internet routers see outside is a view of its own, and never adds.
- **flo compares what you say with what it sees** (D-76). "Reached from the Internet, but not marked as public" is a finding: on the list, on the page of the
  server, and as a kind of alert rule. It counts the Internet clients that began a connection, in the past day, to an address that is not public, and got
  through the firewall. When nobody knows who began, it does not count, and neither does a partner of the class extranet. The other way round, the page of a public server says that nobody came.
- **A range says whether NAT is in use** ([scopes](counting.md#address-scopes)). When it says "no NAT", the form offers "At this address" first, and chooses nothing.

## Which server a flow belongs to

**Each end of a flow has one server at most** (D-74), so the rows of a chart by server add up. The rule is that of a routing table:

1. Take the smallest range that holds the address.
2. In it, an entry with the protocol and the port of the flow wins over one without ports, and that one over an entry without a protocol.
3. When none fits, take the next larger range, and begin at 2 again.

- An entry holds only from Since to Until, by the start of the flow.
- Two servers cannot have the same range with ports that overlap, at the same time, from now on. flo refuses the second one and names the first. A public address
  from an import cannot be refused: there the entry that a person or a file made wins, then the older server.
- The port is that of the server's own end. A client that uses the port 8443 by chance on its own side is no server, unless its address is in an entry.
- **`internal/servers` has this rule once,** with one trie (`bart`) for both kinds of addresses. Each range knows its own entries and, behind them, those of the
  larger ranges around it. So one lookup is enough: about 25 ns with 5,000 servers, where a list takes 14,000. The query layer asks the flow records by the
  same rule, as conditions (`Table.Pieces`), and a test with random entries holds the two together.

## Who counts, and when

**`flo-worker` counts, beside the collector** (D-72). `flod` does not know that there are servers, so this can never cost a flow.

- **Every minute it reads the batches of flow records that are new,** only the counted ones, finds the server of each end, and adds up.
- **A record that lasts longer is spread over time by `internal/spread`,** the same code that `flod` uses. So a total by server is the total of the records, to
  the byte.
- **Each batch counts once.** Before it writes, the worker notes in `server_counted` which batches it takes. After a stop it takes the very same ones again, and
  asks each partition whether they are there.
- **Only a batch that is stored whole counts.** That is every one but the newest, and the newest when `flod` says so.
- **The numbers are 1 to 2 minutes behind.** A question for one server takes the newest batches from the flow records, so its answer is up to date. A chart with
  a row for each server cannot: it ends where the counting ends, and says so.
- **It waits while more than a quarter of the spool is full:** new flows go first.

| Table | Key | Kept |
|---|---|---|
| `server_5m` | time, server, direction, its site, the other server, the other site, application, who started it | `retention.minute_days`, 30 days |
| `server_1h` | the same | `retention.hour_days`, 400 days |
| `server_counted` | collector: up to which batch, and up to when | one row for each collector |

A flow between two servers has two rows, one for each. The direction is that of the server: `in` is what it received. A question must keep one of the two rows:
[`0505_servers.sql`](../../contract/clickhouse/0505_servers.sql) says which, and how the tables and the records join.

## When a server changes

**The days that still have flow records follow the servers of now** (D-73). After each change of an address, a port or a time flo counts these days again, the
newest first, in one job (`count-servers`). Many changes at once make one job. So a mistake in an address is gone from the last 10 days (`retention.flow_days`)
soon after you correct it.

- **Older time stays as it was counted.** A new server has nothing before its first counted day. A page then says "Payroll is counted since" with the day,
  and never shows zero for the time before.
- **Until the job is done, amounts by server can be wrong,** and each answer says so. Charts by 5 minutes follow day by day. Charts by the hour follow at the end
  of the job, because their table has one part for a whole month.
- **A correction of stored flows makes the totals by server again too.** The two wait for each other.
- **The job can take longer than a day, so flow records go by their age while it runs.** A day that lost records before its turn stays as it was counted. The job
  goes on with the others.
- After a restart of `flo-worker` the job begins again from the newest day.

## Where people see servers

- **The list,** grouped by site, by organization, or not at all. A server with addresses at two sites stands under both, and totals count it once.
- **The page of a server** (`/enterprise-servers/12`): who uses it, from which sites, what it needs, and what an outage would touch, for all of its addresses together. A
  client that used two of them counts once. `/servers/{address}` is the same page for one address.
- **The field `server`** in the pickers, Rankings, Over time, Compare, the Sankey, the heatmap, dashboards, alerts, the search and the CSV of a chart.
- **An address says its server:** Look up an address, the card of a host, and Top talkers.
- **Collector health and `flo status`** say up to when servers are counted. More than 15 minutes behind is a warning.

**What a chart by server can hold beside it:** time, site, application, and who started it. With anything else, such as a host or a port, flo refuses in plain
words. **A filter by server goes with everything:** flo then looks for its addresses in the flow records, as far back as those go.

**Lists of servers count each one with all of its own traffic** (D-77), as lists of hosts and sites do ([screens](screens.md#lists-of-hosts-sites-and-servers)).

## Rights

Everybody sees servers. Operators add, change and end them. Only admins delete and import (D-68). The audit has one line for each change of the form, and one for a
file.

- **A file adds and changes.** With `--replace` it also ends what it leaves out, and only what a file brought. It deletes nothing, so older traffic keeps its name.
- **What a person typed stays,** and the plan of the import asks about it. When a person ended a server and the file still names it, the server stays ended until an
  admin says otherwise. A file of published servers works as before: there the import wins (D-69).

## Known limits

- **When `flo-worker` is away for longer than the flow records are kept,** what went in that time is missing by server. When it is back, the servers are counted from
  the oldest whole day of flow records on. Pages say so, and no longer show the older amounts by server, although the tables still have them.
- A list by server cannot be ranked by hosts or by connections: the tables do not have them.
- Many ranges that are public at their own addresses make Internet and cloud slow, because each one is a condition of its own. Single addresses do not.
- When another server has an address of the form, flo names that server and the address, and does not mark the row.
- In the list by site, a server at two sites shows its whole traffic under both.

## What stays out

- A list of proxies (F-18), servers from hirdir or vakr, and a watch on whether a server is up.
- Tags by the hour, and who contacted whom (a way out for [O-15](../DECISIONS.md#open)).
- Charts by the tag or the function of a range ([O-14](../DECISIONS.md#open)).
