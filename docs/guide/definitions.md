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
| Published servers | Which server inside answers for a public address | Flows from the time in Since to the time in Until |
| Host names | What a host is called | Past and new flows |

**See the effect before you save.** **Check** says what the change does to the numbers, and saves nothing.

**Look up an address** on the page Labels. It lists each range that holds the address, who said it, and
which one wins: the smallest.

**Disable before you delete.** Before a change, flo names what uses the thing: groups, applications, tags, alert
rules and dashboards. An admin can delete it only when nothing on that list uses it. **flo does not name shared
links, investigations, or the words of a search that a dashboard keeps.** So disable the thing first, and delete
it when nobody missed it.

## Published servers

**With this list flo joins the two sides of your firewall:** what came to a public address, and the server inside that
answered it. [Insight](insight.md), Internet and cloud, shows both.

- **Add a server** with its public address and port, and its address and port inside. Leave Since empty, and it counts from
  now on. Give an earlier time, and it counts for older flows too.
- **End a server with a time in Until.** Older flows keep it. A published server cannot be disabled.
- **Only an admin can delete one,** and it is then gone for older flows too. Only an admin can import servers, from a CSV or from
  the configuration of a Palo Alto firewall.
- **Take a server that ended out of your file too.** An import that still names it adds it again, from that moment on.
- **Show traffic** opens Explore with the address, the protocol and the port of the server.

## Host names

**The pages show a name beside an address when flo knows one.** The column From says where the name comes from:

| From | It means |
|---|---|
| Given here | Somebody typed it on this page |
| CSV | A file brought it |
| Name server | flo looked it up. That is off as shipped: [Admin](admin.md) says how to turn it on |

- **A given name wins,** also in a search. flo then asks no name server about that host. So you can name an outside address too, and
  its owner learns nothing.
- **Give a name** with **Add a name**, or with **Give a name** in the row of a host that has a looked-up one. Operators and admins can.
- **Only an admin can delete a given name.** When a name server said another one, that one shows again.
- **Many names at once:** an admin imports a CSV with the columns `address` and `name`, up to 200,000 rows, under **Admin,
  Imports** or with `flo import hosts FILE`. A name that somebody typed stays, and flo asks you about it. flo cannot take this import back:
  save the given names of now first, with `flo import download hosts > hosts.csv`.
- **Clear looked-up names** when a name server had wrong ones. An admin can, for all or for a range, here or with `flo names clear`.
  Given names stay. While lookups are on, flo asks again for the hosts with traffic, at most 5,000 every ten minutes.
