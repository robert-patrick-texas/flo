# Admin

**Admins tell flo about the network here, and look after the server.**

![The routers of the demo network](pictures/routers.png)

- **Collector health:** flows a second, memory, disk, and how each router sends.
- **Routers:** a router that sends flows and is not known waits here. Accept it, or ignore it. Then set
  the roles of its interfaces: flo suggests one from the description.
- **A DMZ or a VPN is a site of its own.** Say under Places whose firewall it lies behind, or what it sends counts nowhere
  ([how](../operations/routers.md#a-dmz-or-a-vpn-behind-the-firewall)).
- **A router that measures only its LANs, in both directions:** say under Interfaces that what arrives on its tunnel and on its line is measured where it leaves, or the answers of the
  Internet count nowhere ([how](../operations/routers.md#both-directions-on-the-lans)).
- **Places and Address data:** import a CSV. flo first shows what the file changes, and changes nothing
  until you apply it. You can take an import back. [The files](../../contract/csv.md) have their own page.
  The page of a past import has "Save the file": change it, and import it again. flo keeps the file and the plan of the newest
  20 of each source and kind. Older ones stay in the list without them.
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
  both for `retention.audit_days`. "Save as CSV" gives what the filters show, 50,000 entries at most: the last line of the file
  says when that is not all.

## Clear the audit

Only an admin can, and only on the command line. Look first:

```
sudo flo audit clear --before 2026-06-01 --dry-run
sudo flo audit clear --before 2026-06-01 --reason "Yearly cleanup"
```

This removes what is older than that day, from the audit and from the log of searches, for good. flo says how many entries go
and from what time, and then asks. The audit gets an entry with who cleared it, how much and why. No clearing removes that entry.
A backup from before the clearing still has the old entries, and a restore brings them back.
