# Admin

**Admins tell flo about the network here, and look after the server.**

![The routers of the demo network](pictures/routers.png)

- **Collector health:** flows a second, memory, how each router sends, and [how much space the flows have](#the-space-for-the-flows). **Servers counted** says up to when the traffic
  by server is complete. That is a minute or two ago. flo warns when it is more than 15 minutes: look at `systemctl status flo-worker`.
- **Routers:** a router that sends flows and is not known waits here. Accept it, or ignore it. Then set
  the roles of its interfaces: flo suggests one from the description.
- **A DMZ or a VPN is a site of its own.** Say under Places whose firewall it lies behind, or what it sends counts nowhere
  ([how](../operations/routers.md#a-dmz-or-a-vpn-behind-the-firewall)).
- **A router that measures only its LANs, in both directions:** say under Interfaces that what arrives on its tunnel and on its line is measured where it leaves, or the answers of the
  Internet count nowhere ([how](../operations/routers.md#both-directions-on-the-lans)).
- **Places and Address data:** import a CSV. flo first shows what the file changes, and changes nothing
  until you apply it. You can take an import back, but not one of host names, servers, published servers or AS data. Before you import names, save those of
  now: `flo import download hosts > hosts.csv`. For servers write `servers` or `published-servers` in place of `hosts`. [The files](../../contract/csv.md) have their own page.
  The page of a past import has "Save the file": change it, and import it again. flo keeps the file and the plan of the newest
  20 of each source and kind. Older ones stay in the list without them.
- **Sources:** connect hirdir, vakr, Infoblox, or the address lists of cloud providers. What a source
  supplies is changed there.
- **SNMP credentials:** flo asks routers for the names and the counters of their interfaces with these. It needs
  one before a router with `snmp` in its file has names.
- **Names of hosts:** you can [give them](definitions.md#host-names), and flo can look them up. Lookups are off as shipped. With
  `reverse_dns = true` under `[worker]` in `/etc/flo/config.toml`, flo asks for the names of your own hosts in the background, and
  never for one from outside. A host is one question to one name server, with one second for the answer. flo asks again after
  `names_kept`, 7 days as shipped.
- **Users and Tokens:** three roles. Everybody can look, operators change definitions and dashboards, and
  admins do all. A token is for a program, or for [a screen on a wall](dashboards.md#put-one-on-a-wall).
- **Jobs:** what flo does in the background. First comes what waits or runs, what people asked for, and what failed and has not
  worked since. Under it, **Routine work** has one row for each kind, with how often flo began it by itself in the past 30 days, and
  how often that failed. Choose a kind to see its runs, also those that people asked for. "Back to all kinds" brings the first list back. **count-servers** counts the stored days again after somebody changed a [server](definitions.md#servers). When it waits, its row says
  why, such as for space on the disk.
- **Settings:** where vakr, hirdir and sunstone are. Then the page of a router or a site has a link to
  them.
- **Audit:** who changed what, and when. "Searched" shows who looked for which host or address, and only an admin sees that. flo keeps
  both for `retention.audit_days`. "Save as CSV" gives what the filters show, 50,000 entries at most: the last line of the file
  says when that is not all.

**Long lists.** A list shows 500 rows, and **Show more** brings the next 500. Click the name of a column to sort: flo sorts the
whole list, also the rows that are not loaded. A few columns take 5,000 rows at most, such as the traffic of the past day. With
more, choose fewer with a filter or a search. Audit, Versions and Jobs are always newest first, and so
is a list of more than 500 imports.

## The space for the flows

**flo removes the oldest flow records before the disk is full.** Collector health shows the limit that holds, how near it is, and for
how many days there is space. Three options set limits, and the strictest one counts. Change them with `sudo flo config edit`:

| Option under `[retention]` | Means | As shipped |
|---|---|---|
| `disk_percent` | How full the disk may get | 70 |
| `disk_free` | How much of the disk stays free, such as `"100 GB"` | Off |
| `max_size` | The most that the flows and their summaries take, such as `"500 GB"` | Off |

- **First the oldest day of flow records goes,** one each ten minutes while a limit is exceeded. The summaries stay, so the totals of
  sites, ranges and applications reach back as before.
- **When only the newest day is left,** flo shortens the largest summary. It keeps 7 days by the minute, and this month and the last
  one by the hour. The pages say from when on they have numbers.
- **To reach the limit is no fault.** flo warns when it keeps fewer whole days than `flow_days` asks for: give the disk more space, or ask
  for fewer days. The day of now does not count, also not in the days that Collector health shows. `flo doctor` reports an error when a summary had to go, or when nothing more can go.
- **When other files fill the disk,** flo removes nothing, and says so. Make space there, or give flo a disk of its own.

## Remove flow records

Only an admin can, and only on the command line. Look first:

```
sudo flo flows remove --before 2026-12-20 --dry-run
sudo flo flows remove --before 2026-12-20 --reason "Space for a test"
```

This removes the days before that day for good. flo says how many days and records go, and then asks. Only whole days go, by UTC, and today
always stays. It works also when no router sends. With `--summaries` the older part of the summaries goes too: those by the hour go by
whole months. The audit says who did it and why. `flo backup` has no flows, so nothing brings them back.

## Clear the audit

Only an admin can, and only on the command line. Look first:

```
sudo flo audit clear --before 2026-06-01 --dry-run
sudo flo audit clear --before 2026-06-01 --reason "Yearly cleanup"
```

This removes what is older than that day, from the audit and from the log of searches, for good. flo says how many entries go
and from what time, and then asks. The audit gets an entry with who cleared it, how much and why. No clearing removes that entry.
A backup from before the clearing still has the old entries, and a restore brings them back.
