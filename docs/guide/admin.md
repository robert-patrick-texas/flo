# Admin

**Admins tell flo about the network here, and look after the server.**

![The routers of the demo network](pictures/routers.png)

- **Collector health:** flows a second, memory, disk, and how each router sends.
- **Routers:** a router that sends flows and is not known waits here. Accept it, or ignore it. Then set
  the roles of its interfaces: flo suggests one from the description.
- **Places and Address data:** import a CSV. flo first shows what the file changes, and changes nothing
  until you apply it. You can take an import back. [The files](../../contract/csv.md) have their own page.
- **Sources:** connect hirdir, vakr, Infoblox, or the address lists of cloud providers. What a source
  supplies is changed there.
- **SNMP credentials:** flo asks routers for the names and the counters of their interfaces with these. It needs
  one before a router with `snmp` in its file has names.
- **Names of hosts:** off as shipped, so the pages show addresses. With `reverse_dns = true` under `[worker]` in
  `/etc/flo/config.toml`, flo looks up the names of your own hosts in the background, and never one from outside. A host is one
  question to one name server, with one second for the answer.
- **Users and Tokens:** three roles. Everybody can look, operators change definitions and dashboards, and
  admins do all. A token is for a program, or for [a screen on a wall](dashboards.md#put-one-on-a-wall).
- **Settings:** where vakr, hirdir and sunstone are. Then the page of a router or a site has a link to
  them.
- **Audit:** who changed what, and when. "Searched" shows who looked for which host or address, and only an admin sees that. flo keeps
  both for `retention.audit_days`.
