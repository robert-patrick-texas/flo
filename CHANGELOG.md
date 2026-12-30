# Changelog

What changed for the people who run and use flo. The newest version comes first.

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
