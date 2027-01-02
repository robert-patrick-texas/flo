# Changelog

What changed for the people who run and use flo. The newest version comes first.

## 0.5.2 - 2027-01-02

Pages open sooner, because flo finds out what is new in its tables in a fifth of the time. The update turns this on by itself, and no setting or table changes.

### Changed

- **Pages open sooner.** Before each group of questions, flo looks at what is new in its tables. It now takes that from one list that ClickHouse keeps, and no longer asks each table. The look takes 5 milliseconds and not 25. With 20 million flow records and 5 people at once, half of all pages open within 0.13 seconds (it was 0.31), and 95 of 100 within 0.46 (it was 0.65).

### Fixed

- **A job could lose one of its three tries when `flo-worker` stopped in the moment in which it took the job.** It then waited for a minute. Now the job goes back in line at once.

### Additional Notes

- **The ClickHouse user of `clickhouse.read_user` gets one right more:** `SELECT ON system.parts`, the list of the parts of tables. ClickHouse shows it only the parts of tables that it may read, which are those of flo. `flo setup` and the update give this right.
- **With a ClickHouse that `flo setup` did not set up,** give the right yourself, and then run `sudo systemctl restart flo-api`. With the usual name of the user that is `GRANT SELECT ON system.parts TO flo_read`. Without it all answers are the same and pages are as fast as before, and `flo doctor` names the right that is missing.
- **To go back to 0.5.1:** `sudo flo self-update --rollback` works. All settings are then those from before the update, and everybody must sign in again.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.5.1 - 2027-01-01

Path shows the whole way sooner again, and the way by each gateway a moment later. **`gateways` is no longer in the answer of `POST /path`, which breaks a script that reads it:** see Additional Notes.

### New

- **`POST /path/gateways` gives the way by each gateway,** for everybody who may use `POST /path`. Ask it when `by_gateway` in the answer of `/path` is true.
- **The way by each gateway can be pinned to an investigation** by itself.

### Changed

- **Path no longer waits for the gateways.** The routers of the whole way come first. When traffic with the outside passed several gateways, the new panel "The way by each gateway" follows, last on the page. When it fails, the rest of the page stays. With 20 million flow records, from a site to all of the outside, the whole way comes in 0.46 seconds with 8 processors and 0.87 with 3. That was 0.89 and 1.68 in 0.5.0, and 0.73 and 0.90 in 0.4.0. The gateways follow 0.6 to 0.8 seconds later.
- **The table and the file of "The way each direction took" have the whole way only.** Those of the new panel have the routers of each gateway, with its name and its part of the traffic in columns.
- **`flo path` prints the same rows as before.** When the way by each gateway fails, it prints the whole way, says what is missing, and its exit status is not 0.

### Fixed

- **A page with live data did not finish a question that took longer than 5 seconds.** Each time new flows came, it stopped the question and asked again, so it kept its old numbers. Now the question goes on.
- **A pin of a path said "Everything", and so did a picture of it.** Those of "The way each direction took" name the two ends now.
- **Path showed the routers of the old ends under the names of the new ones** until the new answer came.

### Additional Notes

- **`gateways` is gone from `out` and `in` in the answer of `POST /path`. This breaks a script that reads it.** Ask `POST /path/gateways` with the same body, and give the `from` and `to` of `info` in the first answer as its `time`. Both answers are then about the same minutes. In the new answer `out` and `in` are the lists of gateways. Their routers have no `only` and `little`: the first answer has those.
- **`flo path -o json` has the gateways in another place:** in `gateways.out` and `gateways.in`, and no longer in `out.gateways` and `in.gateways`. CSV and JSON Lines have the same columns as before.
- **Where you copied `flo` to another computer, copy it again.** The old one shows only the whole way, and does not say so.
- **To go back to 0.5.0:** `sudo flo self-update --rollback` works. All settings are then those from before the update, and everybody must sign in again. No table changes by this update.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.5.0 - 2027-01-01

This release checks each new router for you, keeps who talked to whom for 30 days, sets the encrypted traffic of a VPN beside what comes out of it, and counts each packet once however many ways in there are. Every page has help of its own. **No total changes by the update, and `behind_id` of a site is now `behind_ids`, which breaks a script that writes sites:** see Additional Notes.

### New

- **First week, a page under Admin.** flo checks each new router for 7 days and says Good, Fix or Not known: whether it sends, its fields, timeouts, clock and losses, the roles of its interfaces, whether each conversation counts once, and its bytes against the counters. For a Fix it shows what to type, for Cisco IOS XE and for Junos. `flo routers check [ROUTER]` says the same in a terminal. Its exit status is 1 while something is to fix.
- **flo proposes where the traffic of an interface is measured,** as it arrives or where it leaves. It sees that in the flow records of the past hour. An admin confirms a proposal or turns it down, on First week, on the page of the router or under Interfaces. flo changes nothing by itself.
- **Host pairs: who talked to whom by the hour, for 30 days as shipped.** Relationships, Hosts lists each host that a host talked to, with the application, the bytes each way, the hours, and the first and last time. For two hosts a chart shows what they sent each other. `flo pairs HOST [HOST]` and `POST /relations/pairs` give the same list.
- **VPN and partners, a page under Insight.** For each VPN, zero trust service and partner it shows the encrypted traffic outside the firewall beside what comes out of it inside, and whether the two fit. It also says when a backup tunnel carries the traffic, when a tunnel is silent for a day, when traffic comes in by one tunnel and goes out by another, and when people come in at a gateway where flo does not count them. Admins add connections there, by the API, or with `flo import connections FILE`. `flo connections` and `flo connections show NAME` print the page.
- **A site can lie behind several firewalls,** 8 at most, such as a pool whose people come in at the nearest gateway. What it sends counts once, at the firewall where it comes in.
- **An interface with the role hosts or cloud can count only sources at sites that you name.** Use it where traffic crosses the server network of another data center, or a cloud, after it has counted. It stands in the form of the interface as "Traffic enters here from", and in `interfaces.csv` as the column `only_sites`.
- **Counted once, a panel on Data quality.** Each hour flo checks a sample, and says where a conversation counted twice or nowhere. An admin confirms there what mends it.
- **flo shows by which gateway traffic with outside leaves and comes back.** The panel Ways has each gateway with its traffic, its sites and hosts, and the addresses that the outside sees. A site with its own Internet line is a gateway too. Site by gateway shows which site goes by which one, where answers come in by another, and when a site changed. They stand on Internet and cloud, on the page of a host outside, and in Explore. `flo top gateways` and `flo top sites,gateways` print them.
- **Path shows each gateway as a way of its own,** with its share. What no router at a firewall saw is there as "Not seen".
- **Every page has help.** Press Help at the top right, or the key `?`. It says what each section shows, what you can do there with your role, and what the words mean. A ? beside the title of a chart that is hard to read says how to read it, and buttons with only an icon have a tip.
- **An admin can change the numbers by which flo judges new routers and tunnels:** Admin, Settings, Limits, or `flo limits list` and `flo limits set`. A change works at once and is in the audit.
- **Two options for Host pairs:** `retention.pair_days` says how long they stay, 30 as shipped. `retention.pair_percent` is the most that they take of the disk, 10 as shipped. Both work without a restart.
- **Collector health, `flo status` and Prometheus say up to when Host pairs and tunnels are counted.** The figures are `flo_pairs_counted_timestamp_seconds` and `flo_tunnels_counted_timestamp_seconds`.
- **A page about one address names the other addresses of the same host,** such as its IPv6 one. One click shows all of them in Explore. `flo explain` names them too.
- **Jobs says what each kind of job does.**
- **The guide has a page on the help inside flo,** and the guide for routers has the lines to type for each check.

### Changed

- **Plain words on every page, in every message and on the command line.** Sentences are shorter, and each thing has one name. A script that looks for the text of a message can need a change.
- **Rankings by the hosts that somebody met, the graph of hosts, and the clients and destinations of Top talkers reach back as far as Host pairs,** and not only as far as the flow records. Connections still need the flow records.
- **New destinations compares with all days of Host pairs.** A network is new when no host pair of those days has it, so the list can be shorter than before. The page says since when flo compares.
- **Hosts that contact many others has its usual values from Host pairs too,** for days whose flow records are gone.
- **In `sites.csv` the column `behind` takes several codes** with a space between them.
- **An interface that gets another role than hosts or cloud loses its list of sites.**
- **Welcome leads to First week while a router is new.** Before, the step Flows always led to Data quality.
- **When a limit of the disk is exceeded, days of Host pairs without flow records go first,** and then flow records as before. `flo flows remove --summaries` takes Host pairs and the tables of VPN and partners too.
- **Unknown traffic shows first what needs work, and counts only that.** What a firewall turned back after it had counted stands below, under "No fault". It no longer lists what the only gateway of a site turns back and counts. `GET /quality/unknown` has `no_fault` for each row and for the list.
- **A router that was silent and sends again says "Was silent",** with both times. `GET /quality/routers` has `until` for it.
- **Top talkers names two lists by what a row has:** Most clients and Most destinations. The API and `flo top talkers` keep their names.
- **A time has its day when it is not today,** or when the period is longer than a day.
- **Organizations names who is not in the chart "Who uses the network", and why.**
- **The note about conversations with one direction says why:** maybe nobody answered, or no router reported the other direction.
- **The preview of a new role says that its number is that of the interfaces you chose.** Counting the past again can correct other routers too.
- **The page of an interface names routers that count without framing** when the flows explain more than all. Junos does so by default.
- **`flo server` and `flo explain` read an address in any form,** such as `2001:DB8::10`, as the same host.
- **The menu of a phone shows the pages of a group side by side,** so it is shorter.
- **The top of a page about one outside address says whose in and out it has:** those of that address. "Started here" is now "Started by this address".
- **A list of hosts or sites says so when it shows more than your choice,** so that you can choose another one. The note is "Not only your choice".
- **The demo network has two VPNs, a zero trust service and a partner with two tunnels.** Make the demo again to see them.

### Fixed

- **Counting stored flows again could leave out the newest flows from before the change,** when they belong together with others that changed.
- **The traffic by server could lack the first minutes of a new collector.**
- **Data quality, the notes about gaps and Path kept a fault of a router that somebody had set up anew,** when it sends from another source ID since. Such a fault now goes within an hour.
- **An open list inside a form closed the whole form with Escape,** and what somebody had typed was gone.
- **Path said "Only this way" of a router that the other direction passed too, with little traffic.** It says "Mostly this way" now. The list of sites whose two directions differ names such routers too.
- **`flo conversations` could print a conversation twice** when new flows changed the order while it read a long list. It now says that one can be missing.
- **The guide used old names for four faults on Data quality.**

### Additional Notes

- **No total changes by the update.** The two new settings for several ways in are off until an admin turns them on. flo proposes them on Data quality, under Counted once, where it sees the need.
- **`behind_id` of a site is `behind_ids` now, a list. This breaks a script that writes sites by the API,** and one that reads this field. The CSV files work as before.
- **After the update flo counts the stored days once for Host pairs.** Admin, Jobs shows it as count-pairs. It can take hours for a large network, and never holds up a flow. Until it is done, each page works from the flow records as before. A day needs as much free space as its flow records take, and 256 MB. The count ends at the first day for which the disk has no room, and Host pairs then begin with the day after it.
- **Host pairs take up to 10 percent of the disk of the flow database.** When they take more, their oldest day goes, but never one of the newest 2 days. Change `retention.pair_percent` with `sudo flo config edit`.
- **On a server that is at a limit of its disk, Host pairs take the place of some days of flow records,** such as 2 of 10 in one test. To keep those days, set `retention.pair_days` to 0 right after the update.
- **Host pairs name people's computers, and keep for 30 days who talked to whom.** To turn them off, set `retention.pair_days` to 0. flo then removes what is there, and each page works from the flow records.
- **`flo status` has two more lines, HOST PAIRS COUNTED and TUNNELS COUNTED.** Its CSV has the new columns `pairs_counted` and `tunnels_counted` before `alerts_open`. `flo path` has a new column, `gateway`, after the first one. When traffic passed several gateways, a router can have a row for each. `flo path` without two ends has two new columns at the end, `out_little` and `in_little`. A script that reads the columns by their place must follow.
- **A site or a provider list that a connection of VPN and partners names cannot be deleted.** The answer names the connection.
- **Path from a site to all of the outside takes longer than before,** because it now shows each gateway: about 1.2 times as long with 8 processors, and nearly twice with 3. With 20 million flow records that was 0.9 and 1.7 seconds. To one outside address it is as fast as before.
- **For people who read the flow database themselves:** `why` in the table `removed_part` has three new values, `share`, `age` and `count`. With `count` nothing went: flo had not counted the time before. Choose by `why` when you ask what flo removed.
- **The ranges by which flo judges a tunnel, and 90 to 102 percent of the counter, are estimates.** Change them under Limits when your gateways or routers show other numbers.
- **To go back to 0.4.0:** `sudo flo self-update --rollback` works. All settings are then those from before the update, so your connections, limits and lists of sites are gone. Everybody must sign in again.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.4.0 - 2026-12-31

This release lets you name your servers, shows who talks the most, and ranks hosts and sites by all of their own traffic. **After the update flo counts the stored days once, and the order in lists of hosts and sites changes:** see Additional Notes.

### New

- **Servers, a page under Definitions.** Give a server a name, such as Payroll, with its addresses, ranges and ports. flo then shows its traffic by that name. The list is grouped by site, by organization, or not at all, and shows what flo knows of each address: site, organization, label, function and tags. Operators and admins add, change and end servers, and everybody sees them. Only admins delete and import them.
- **Each address of a server says how the Internet reaches it:** not at all, at this address without NAT, or at another address. So a server can have IPv4 behind NAT and IPv6 without.
- **A new server has the traffic of the stored days too,** 10 days as shipped, and not only that of new flows. After each change flo counts these days again.
- **A page for each server, for all of its addresses together:** who uses it, from which sites, what it needs, and what an outage would touch.
- **Server is a filter and a field:** at the top of each page, in Rankings, Over time, Compare, the Sankey and the heatmap, on dashboards, in alerts, and in the search as `server:payroll`. Look up an address and the card of a host name the server of an address.
- **"Reached, not marked":** flo says when clients on the Internet began a connection to a server at an address that is not marked as public, and got through the firewall. It stands on the list and on the page of the server, and an alert rule of the kind Reached server tells you.
- **Top talkers, a view in Explore.** Eight short lists side by side for what you selected: volume, received, sent, packets, connections, clients, destinations, and what grew most. The rows are hosts, sites or applications.
- **flo counts connections.** A connection is one pair of addresses and ports with its protocol, however many flow records it has. Clients are hosts that began one, and destinations are hosts to which one was begun.
- **Import servers from a CSV,** one row for each address: under Admin, Imports, or with `flo import servers`. With `--replace` it ends the servers that a file brought before and this one leaves out, also those from a file `published-servers`. Their older traffic keeps its name.
- **New commands:** `flo servers list`, `show`, `add`, `change`, `end` and `delete`, `flo top servers` and `flo top talkers`. The terminal page has a list of servers.
- **Collector health and `flo status` say up to when servers are counted.** More than 15 minutes behind is a warning. Prometheus gets `flo_servers_counted_timestamp_seconds`.
- **Internet and cloud shows servers that are public at their own address,** without NAT, beside the published ones.
- **A panel of a dashboard says when its numbers begin later than the period of the page,** and why. Before, it showed the amounts of a few days under a period of 30 days without a word.

### Changed

- **Lists of hosts and sites count each one with all of its own traffic,** at both ends of a flow: Busiest hosts and Busiest sites, Rankings, the map, the wall with every site, dashboards, the terminal page, `flo top hosts` and `flo top sites`. Before, a flow stood at one end only, the field site when nothing was selected. Shares, Over time, the Sankey, the heatmap, What changed and `flo compare` count as before.
- **Servers takes the place of Published servers.** The update gives each published server the server with its name. The old addresses of the page lead to the new one.
- **A public address from a file or a firewall joins the server with its name,** and flo makes that server when there is none.
- **A global IPv6 range of yours without a scope passes the firewall without NAT.** Before, flo took it for translated, and Data quality reported NAT gaps that were none. IPv4 stays as it was, and `fc00::/7` is private.
- **From a Palo Alto rule that translates a global IPv6 range on the way to the Internet,** flo suggests the scope `registered-internal`.
- **A correction of stored flows makes the totals by server again too,** so it takes longer. flo takes in new flows during that part.
- **The limits of the disk, the days that flo keeps and `flo flows remove` include two more summaries:** Servers by 5 minutes and Servers by the hour.
- **Host names says "flo" and who gave the name,** in place of "Given here".
- **A site can be deleted when only a published server names it.** The public address then has no site.
- **A form under Admin puts the cursor in the first field with a mistake.**

### Fixed

- **When flo refuses a change and the reason belongs to no single field,** the focus goes back to the button below the reason. Before, a person who uses the keyboard had to begin at the top of the page again.
- **On a phone, the link to the traffic of a row stood too close to the button below it.**
- **A large import of published servers is much faster:** 4,000 rows take about 4 seconds.

### Additional Notes

- **The first count.** After the update flo counts the stored days once. This takes minutes for a small network, and can take hours for a large one. It never holds up a flow. Admin, Jobs shows it as count-servers and says how far it is. Until it is done, a server has no amount, and `flo status` can warn that the servers were never counted.
- **Hosts and sites stand in another order than before.** Data centers and their servers stand on top on most days, and their numbers are larger. What two hosts or two sites exchange is in both rows, so the rows add up to more than the total. **A script that adds up the rows of `flo top hosts` or `flo top sites` now gets more than the total:** let it read the total. In the API, `/query` answers as before unless `both_ends` is true.
- **With a router, an interface or a circuit selected, In and Out in these lists are those of the host or the site,** and no longer those of the interface. So `flo top sites --router NAME` can give the two the other way round than before.
- **Look at the scopes of your IPv6 ranges.** When your firewall translates IPv6, give the range the scope `registered-internal`. The scope changes findings and words, and never a total. Records that are stored already keep their old scope, so Data quality can show old NAT gaps until those days are gone.
- **`/published-servers` can no longer be changed by the API.** To change a public address, change its server: `/enterprise-servers`. Scripts can still read the list.
- **After the update, two published servers that lead to the same address and port inside are two servers with one address.** All of their traffic goes to one of them: to the one that a person typed, or else to the older one. When people typed both, flo asks for one of them to give the address up, or to end, before it saves another change of either one. When a file or a firewall brought one of them, flo does not ask: look for such pairs in the list of servers, under Inside.
- **Lists of hosts with an application or a port selected take about twice as long,** because each host now stands there with all of its own traffic.
- **Connections, clients and destinations go back only as far as the flow records.** With more than 100 million records in the selection the numbers are estimates, within about 1.5 percent, and flo says so.
- **`flo status -o csv` has a new column, `servers_counted`,** before `alerts_open`.
- **To go back to 0.3.0:** `sudo flo self-update --rollback` works. All settings are then those from before the update: the servers that you named are gone, and so is every other change since then. flo lists these changes first. Everybody must sign in again.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.3.0 - 2026-12-30

This release keeps the flows within the space that you give them, and lets you give names to hosts. **There is no way back to 0.2.0 after this update:** see Additional Notes.

### New

- **Two more limits for the disk.** `retention.disk_free` keeps an amount free, such as 100 GB. `retention.max_size` is the most that the flows and their summaries take. Both are off as shipped, and the strictest one of the three counts.
- **flo shortens a summary when nothing else helps.** When only the newest day of flow records is left and a limit is still exceeded, the oldest part of the largest summary goes. 7 days by the minute always stay, and so do this month and the last one by the hour. The pages say from when on they have numbers.
- **Collector health shows the space for the flows:** which limit holds and how near it is, what flow records and summaries take, how many days of flow records are there, and for how many days there is space.
- **Remove older flow records yourself:** `flo flows remove --before DATE`, with `--summaries` for the older part of the summaries too. Only an admin can. flo shows first what would go, and the audit keeps who did it and why. It also works when no router sends.
- **Host names, a page under Definitions.** It lists the name of each address, and where it comes from. Operators and admins give a host a name of their own, also one outside. A given name wins over the one from a name server, on every page and in a search, and flo then asks no name server about that host.
- **Import names of hosts from a CSV** with the columns `address` and `name`, up to 200,000 rows: under Admin, Imports, or with `flo import hosts`. `flo import download hosts` gives the file.
- **Clear looked-up names,** all or those in a range, on the page Host names or with `flo names clear`. flo then asks the name servers again. Only an admin can, and given names stay.
- **`worker.names_kept`** says how long a looked-up name is good before flo asks again: 1 hour to 90 days, 7 days as shipped.
- **Four figures for Prometheus:** `flo_flow_limit_bytes`, `flo_flow_limit_used_bytes`, `flo_flow_record_days` and `flo_flow_record_days_wanted`.

### Changed

- **To reach the limit of the disk is no longer a fault.** The warning "The flow disk is full in less than a week" is gone. flo warns when it keeps fewer days of flow records than `retention.flow_days` asks for. `flo doctor` reports an error when flo had to shorten a summary, or when nothing more can go.
- **When other files fill the disk,** flo removes nothing if all that it may remove takes less than a tenth of the used space. Before, only the flow records counted for this.
- **The demo network gives way before your own flows do,** also while nobody looks at it.
- **When flo removes data early, it says by how much the limit was exceeded.** `flo spool status` shows it.
- **The warning about a failed correction of stored flows says which one it was:** its kind, its time, and why flo started it.
- **flo asks first for the names of the hosts that wait the longest,** so each host with traffic gets its turn.

### Fixed

- **A good correction of stored flows no longer hides a failed one** of another kind, or for something else, over the same time. The warning stays until the same work is done.
- **`flo tag add` refuses a search that it cannot use before it starts,** also with `--dry-run`. Before, the job failed and its warning stayed.
- **After the clock of the server had been ahead, a full disk no longer removes the flow records of today.**
- **At midnight flo no longer removes one day too many** when the disk is near its limit.
- **A damaged file in the spool no longer keeps flo from sending lost flows again.**
- **When flow records go while a correction of stored flows runs, the summaries of those days stay as they were.** Before, they could lose traffic.
- **The days that are left on the disk are right again after a start.** They were far too few when the first minute of a collector had no measure of the disk.
- **Lists, the plan of an import and Data quality show no amount for a time whose flow records went early.** Before, they showed what was left as if it were all.
- **Compare says "No longer kept" when nothing is left of the other period.** Before, it said that the line did not load, and "Try again" never helped.
- **A name that is none, such as `..`, is no longer taken** from a name server.
- **An import of published servers or AS data no longer offers "Take it back":** that never worked. Correct single things on their pages.

### Additional Notes

- **There is no way back to 0.2.0.** `flo self-update --rollback` refuses it and changes nothing. An update that fails still goes back by itself. To keep a second way, run `sudo flo backup` before the update: `flo restore` on a new server with 0.2.0 brings the settings back, and no flows.
- **`disk_days_left` has a new meaning,** in the API and as `flo_disk_days_left` for Prometheus: the days until flo begins to remove data early, and no longer until the disk is full. 0 means that the limit is reached, which is no fault. Change an alarm that you built on it.
- **`flo status` calls the same figure SPACE FOR,** and no longer DISK FULL IN.
- **The table `removed_day` in the flow database gets no more rows.** The new table `removed_part` lists all that went early. Change your own questions to the database that read the old one.
- **Operators have a new right:** they give names to hosts and change them. Before you update, look at which people and which tokens have this role, under Admin, Users and Admin, Tokens.
- flo keeps a looked-up name that it no longer asks for 120 days, and not 90.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.2.0 - 2026-12-30

This release sorts long lists in full, lets operators look after the published servers, and shows first the jobs that need a look.

### New

- **Long lists sort in full.** With more than 500 rows, a click on a column sorts the whole list, and not only the rows that are loaded. This holds for the lists under Admin, for published servers, and for watched and threat ranges. S2 stands before S10, and what is not known stands last. Audit, versions, jobs and a long list of imports stay newest first.
- **Published servers stand under Definitions, and everybody can see them.** Operators and admins add and change them. Only admins delete them and import a file. The old address leads to the new page.
- **Show traffic beside a published server** opens Explore with its address, its protocol and its port.
- **Admin, Jobs begins with what needs a look:** what waits or runs, what people asked for, and what failed and has not worked since. Under it, routine work has one row for each kind, with its runs, its failures and the last good run. A click on a kind shows its runs.

### Changed

- **Long lists open faster.** With 50,000 rows the first page of circuits, interfaces, published servers and ranges comes 3 to 15 times as fast as before. The list of jobs is about 12 times as fast with 4,300 jobs.
- **The list of published servers says when a server ends,** and the form says how to end one.
- **A table goes back to its top when you sort it.**
- **SNMP credentials** sort by their version in the column How.

### Fixed

- **An import no longer takes away the end of a published server.** When the file changed the name or the site of the server, the server stayed published for good.
- **The CSV of published servers has each one that is still published,** also when it ends later. Before, it left that one out, and importing the whole file again ended it at once.
- **"Show more" works after a long name with letters such as "ö".** Before, the next page failed.
- **An alert behind some routers can say again that the traffic stopped.** It never did when one part of the router sends only templates and no flows.
- **Sorting more than 5,000 interfaces by traffic says at once that these are too many.** Before, it could say that the database was away.
- **A chart with several gaps names the longest one that has room for the words.** Before, it said nothing when the first gap had no room.
- **IPv6 ranges sort by their address,** and not as text.
- **Jobs that a person asked for carry their name,** also when flo had planned the same work already, and also the check of a file that root or a token brought.
- **The question before you delete a published server** no longer tells you to disable it first, which was not possible.

### Additional Notes

- **Operators have a new right:** they add, change and end published servers. Before you update, look at which people and which tokens have this role, under Admin, Users and Admin, Tokens.
- An import that still names a published server that ended adds it again. Take it out of the file too.
- The update adds a collation, `flo_natural`, and four indexes to the settings database. It changes no setting of PostgreSQL, and no option of flo.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.1.1 - 2026-12-29

This release corrects what flo says about the newest minutes, first of all on the page Security. It also corrects words on the charts that ran into each other or were left out.

### New

- **The documentation is a website,** with [screenshots](https://robert-patrick-texas.github.io/flo/docs/screenshots/) of the main pages: https://robert-patrick-texas.github.io/flo/.

### Fixed

- **Security: a host that tries again and again keeps its verdict.** Before, each new try changed "stopped" to "cannot tell" for some minutes, also for the hours before. Now flo keeps the verdict, and says that the last minutes are too new to tell.
- **Security: flo no longer blames a healthy router.** It said "was silent or lost records" of a router whose last minute was not stored yet. It did the same when your selection held only the answers of the firewall.
- **Security and alerts: "stopped" waits until it is sure.** Before, flo could say it for some minutes when the router outside the firewall had just failed. It could also say it for as long as the active timeout of that router lasts, which is 30 minutes on a Cisco router as shipped.
- **Alerts: a router that falls silent no longer looks like one without traffic.** For some seconds it did, and an alert for low traffic could open on that.
- **A new router is no longer called silent in its first two minutes.** The page of the router says that flo has not measured it yet.
- **Data quality: a router that came back is no longer called silent** for two minutes more.
- **Charts: "No data from ..." is no longer left out where a gap is near the left edge, or in the middle on a phone.** It stands clear of "Inbound" and "Outbound". Where there is little room it says "No data" only. In the chart of a line against its rate it no longer touches the words about the whole line.
- **Charts of amounts on a phone:** the words about a cut first and last point no longer cover the unit.

### Additional Notes

- **Set the active timeout of each router to 60 seconds,** as the [guide](https://robert-patrick-texas.github.io/flo/docs/operations/routers.html) says. With a longer one, the page Security needs that much longer for its verdict.
- An alert about a threat says that the firewall stopped it only when all records up to that minute are there. The page Security has the verdict some minutes later. When the clocks of two routers differ, the alert can still be wrong: the [roadmap](https://github.com/robert-patrick-texas/flo/blob/main/docs/ROADMAP.md) has the case.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.

## 0.1.0 - 2026-12-29

The first release of flo: a collector for NetFlow v9 and IPFIX, the web pages and the command line, in one package for one server. Everybody can install it. Begin with a few of your routers, beside the tools that you have.

### New

- **Counts each flow once.** Several routers report the same traffic. flo keeps every record, and counts a packet where it enters your network, by the role that you give each interface. Every total says how complete it is, and Data quality says what is missing and why.
- **Collector.** NetFlow v9 and IPFIX from the routers that you accept, over IPv4 and IPv6. Flows wait on disk while the database is away. A restart loses none when the receive buffer is large enough: `flo doctor` checks it.
- **Networks as they are.** flo handles several Internet gateways, and field sites with their own line to the Internet. It handles tunnels to your own network and to cloud security services. A DMZ or the people on a VPN get a site of their own, with their own totals.
- **Routers that measure on their LANs only.** Where a tunnel carries MPLS labels, a flow monitor for both directions on each LAN is enough. On the page Interfaces you say once that the tunnel and the Internet line are measured where their traffic leaves. Each packet still counts once, and flo names a LAN that lacks its monitor.
- **Explore.** From the headline to one conversation, with the routers that saw it. Click anything in a chart to narrow it, compare two periods, or look up an address.
- **Insight.** See your Internet and cloud traffic, and who talks to whom between sites and organizations. See contacts with known threats, and hosts that act in an unusual way. See how full each circuit is, with a forecast, and the path of a conversation.
- **Dashboards and walls.** Use the built-in dashboards, or make your own from most charts. A wall display fills a large screen with a token in the place of a sign-in. The screen stays on, and "Keep open" keeps you signed in at a dashboard.
- **Alerts.** Rules for traffic, circuits, routers, hosts with many contacts, and contact with watched or threat ranges. Messages go out by webhook and syslog. Both are off at first.
- **Investigations.** Pin charts with notes and a ticket number, and open them again later with the same selection and time.
- **Your own names.** Labels, traffic groups, applications, tags, organizations and published servers. You see the effect of each one before you save it.
- **Imports.** flo reads CSV files, the bundle of hirdir, and interfaces and counters from vakr. It also reads networks from Infoblox, address lists of cloud providers, AS data, and a Palo Alto configuration. Each import shows its plan first, and can be taken back.
- **Command line and terminal.** `flo` answers the same questions as the pages, as a table, JSON or CSV. `flo tui` shows the network in a terminal.
- **Operation.** `flo setup` installs both databases, `flo doctor` finds what is wrong, and `flo backup` and `flo restore` keep your settings. `flo self-update` takes signed releases only, and goes back by itself when a new one does not work.
- **Accounts.** Three roles: read-only, operator and admin. The audit says who changed what, who signed in, and who searched for which host.
- **A demo network.** `sudo flo demo` fills every page with ten days of made-up traffic. So you can look around before a router sends.

### Additional Notes

- **No real router has sent flows to flo yet.** The guide has settings for Cisco IOS XE and Junos. They come from the makers' documents, not from a test. Begin with one router of each model, and compare a day of one interface with its own counters. Do not trust the totals of a Juniper router before a capture of it was checked.
- **Set the active timeout of each router to 60 seconds.** Cisco ships 30 minutes. With that, flo calls the last half hour incomplete.
- **Try the form "on their LANs only" on one router first.** Look at its records of traffic that came out of the tunnel and left by a LAN. They must name the tunnel as the input interface. Where they name the Internet line or 0, do not use this form. The [guide for routers](https://github.com/robert-patrick-texas/flo/blob/main/docs/operations/routers.md#both-directions-on-the-lans) says how to look.
- **Do not measure guests and tenants yet, where they have VRFs of their own.** Their addresses can be the same as yours, and flo cannot tell them apart yet.
- Infoblox, Palo Alto and SNMP are tested against made-up systems only.
- One server holds everything: there is no second one that takes over. With about a billion stored records, pages that count hosts become slow for several people at once.
- Name lookups, SNMP, alert messages and the daily update timer are off as shipped.
- TypeScript stays at version 6 for now, because the tools of Svelte do not take version 7 yet.
- The [roadmap](https://github.com/robert-patrick-texas/flo/blob/main/docs/ROADMAP.md) has the known limits and what comes next.
