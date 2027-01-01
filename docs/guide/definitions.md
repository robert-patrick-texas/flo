# Definitions

**The definitions say what your words mean.** Everybody can look at them. Operators and admins change
them, and only admins change organizations. Only admins delete.

![The labels of the demo network](pictures/labels.png)

| Page | Says | A change counts for |
|---|---|---|
| Labels | Which ranges have a name such as Contractors | Past and new flows |
| Groups | What Enterprise or Internet includes and leaves out | Past and new flows |
| Applications | Which rule makes a flow Backup or Web browsing | New flows. An admin can count the stored ones again |
| Tags | A mark on flows, such as Migration | New flows |
| Organizations | Which part of the company an address belongs to | Past and new flows |
| Servers | Which addresses and ports a server has, and how the Internet reaches it | New flows, and the days that still have flow records |
| Host names | What a host is called | Past and new flows |

**See the effect before you save.** **Check** says what the change does to the numbers, and saves nothing.

**Look up an address** on the page Labels. It lists each range that holds the address, who said it, and
which one wins: the smallest.

**Disable before you delete.** Before a change, flo names what uses the thing: groups, applications, tags, alert
rules and dashboards. An admin can delete it only when nothing on that list uses it. **flo does not name shared
links, investigations, or the words of a search that a dashboard keeps.** So disable the thing first, and delete
it when nobody missed it.

## Servers

**Name your servers once, by address and port.** flo then shows their traffic by that name: in the search as `server:payroll`, as a filter at the top, as a row in
[Rankings](explore.md), on dashboards and in alerts.

**Add a server** with **Add a server**. It has a name, and one row for each address:

| In the row | Write |
|---|---|
| Inside | An address or a range, IPv4 or IPv6. Paste a list, and each address gets a row |
| Protocol and Ports | Empty is all of them. `443 8000-8100` are single ports and a range |
| Reached from the Internet | **No.** Or **At this address,** when the firewall passes it without NAT. Or **At another address,** with the public address and port |

- **Check first.** flo says what changes, and saves nothing yet. When another server has the same address and port, it names that server.
- **The smallest range wins.** A server with the range `198.51.100.0/24` and another one with `198.51.100.20` go well together: the second one has that address, and the first
  one has the rest. In one range an entry with the right port wins.
- **flo counts the stored days again** after each change of an address, a port or a time, the newest day first. So a new server has traffic for the days that still have flow records, 10
  as shipped. Until that is done the pages say so, and an amount can be missing or old. Older days stay as they were counted.
- **The page of a server** says who uses it, from which sites, what it needs, and what an outage would touch, for all of its addresses together. Click its name.
- **Site, organization, label and tags** beside an address come from your address data. Change them there.

**"Reached, not marked"** in the list: clients on the Internet began a connection to an address of this server that says No, and got through the firewall. Either the row is wrong,
or the firewall lets in more than it should. Partners do not count here: give their ranges the class `extranet`. An alert rule of the kind **Reached server** tells you when it happens.

**End a server with a time in Until.** Older flows keep its name. A server cannot be disabled. Only an admin can delete one, and its name is then gone from older flows too.

**Many servers at once:** an admin imports the file `servers`, with one row for each address, under **Admin, Imports** or with `flo import servers FILE`.
[The files](../../contract/csv.md) have their own page.

- What a person typed stays, and flo asks you about it. A server that a person ended stays ended.
- With `--replace`, flo also ends the servers that a file brought before and this one leaves out. **That holds for `servers` and `published-servers` together:** each of
  the two also ends what the other one brought. So keep all servers in the file `servers`. `flo import download servers` writes them with their public addresses.
- flo cannot take this import back. Save the list of now first: `flo import download servers > servers.csv`.

**Public addresses from a firewall:** an admin can also import the file `published-servers`, or the configuration of a Palo Alto firewall. Each public address joins the server with its name,
and flo makes that server when there is none. It holds from the import on, so older traffic is not that of the server. **Take one that ended out of your file too:** such an import adds it again, from that moment on. When a file gives a public
address to a server while you have its form open, flo refuses the old form and says so.

## Host names

**The pages show a name beside an address when flo knows one.** The column From says where the name comes from:

| From | It means |
|---|---|
| flo, and a name | This person gave it in flo |
| CSV | A file brought it |
| Name server | flo looked it up. That is off as shipped: [Admin](admin.md) says how to turn it on |

- **A given name wins,** also in a search. flo then asks no name server about that host. So you can name an outside address too, and
  its owner learns nothing.
- **A host with several addresses,** such as IPv4 and IPv6: give each of them the same name. The search box then finds all of them, and the page of one
  address names the others.
- **Give a name** with **Add a name**, or with **Give a name** in the row of a host that has a looked-up one. Operators and admins can.
- **Only an admin can delete a given name.** When a name server said another one, that one shows again.
- **Many names at once:** an admin imports a CSV with the columns `address` and `name`, up to 200,000 rows, under **Admin,
  Imports** or with `flo import hosts FILE`. A name that somebody typed stays, and flo asks you about it. flo cannot take this import back:
  save the given names of now first, with `flo import download hosts > hosts.csv`.
- **Clear looked-up names** when a name server had wrong ones. An admin can, for all or for a range, here or with `flo names clear`.
  Given names stay. While lookups are on, flo asks again for the hosts with traffic, at most 5,000 every ten minutes.
