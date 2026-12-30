# Changelog

What changed for the people who run and use flo. The newest version comes first.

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
