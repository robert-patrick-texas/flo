# Changelog

What changed for the people who run and use flo. The newest version comes first.

## Unreleased

The first version: a collector, the command line and the web pages on one server.

### New

- **Collector.** `flod` takes NetFlow v9 and IPFIX from registered routers, over IPv4 and IPv6. It counts each flow once, by the role of the interface where it enters the network. Flows wait on disk while the database is away. A restart loses none when the receive buffer is large enough: `flo doctor` checks it.
- **A DMZ and a VPN behind the firewall.** A site can say whose firewall it lies behind, on the page Places or in the column `behind` of `sites.csv`. What it sends then counts only where it arrives from that firewall, once, and the site has its own totals, page and completeness. Traffic that a firewall turns back never counts again. `flo site list` shows where each site lies, and `flo site rebuild` counts stored flows again.
- **Routers that measure on their LANs only.** An interface can say that what arrives there is measured where it leaves, on the page Interfaces or in the column `measured` of `interfaces.csv`. So a site whose tunnel carries MPLS labels can have a flow monitor for both directions on each LAN, and none on the tunnel and the line to the Internet. Each packet still counts once. Data quality names a LAN that lacks a monitor, and an interface that has one too many. Where nobody turned on what leaves by the LANs, each answer says that the traffic from the Internet is missing. `docs/operations/routers.md` has the settings for the router.
- **Explore.** From the headline to one conversation, with the routers that saw it. Click anything in a chart to narrow it. Compare two periods, look up an address, see each site by the hour of the day, and see how full a circuit is. The browser remembers the last period.
- **Dashboards.** Built-in ones and templates. Make, copy, arrange, share, import and export your own, and go back to an earlier version. The screen stays on while a dashboard or a wall is open, over HTTPS. With "Keep open" you stay signed in while a dashboard stands there untouched. Most charts have "Add to dashboard".
- **Wall displays.** A dashboard fills a large screen and turns its pages, with a token in the place of a sign-in.
- **Insight.** Internet and cloud, with published servers, also for ICMP, and both sides of the firewall. Relationships between sites, groups and organizations. Security, with threat contacts and unusual hosts. Capacity, with a forecast for each circuit. Path, with the routers that carried a conversation each way.
- **Pages of single things.** Each site, router, interface, application, server and host has its own page. A name on any page leads there, and so does the inside address of a published server.
- **Investigations.** Pin charts with notes and a ticket number, and open them again with the same selection and time.
- **Demo and Welcome.** `sudo flo demo` shows a made-up network with ten days of traffic on every page. Welcome says what is set up and what comes next. The user guide is in `docs/guide`, and every page has short help.
- **Alerts.** Rules for traffic, unusual traffic, circuits, routers, hosts with many contacts, and contact with watched or threat ranges. Messages go out by webhook and syslog. Both are off at first. Most charts have "Make an alert".
- **Definitions.** Labels, traffic groups, applications, tags and organizations, each with its effect before you save it.
- **Data quality and Admin.** What is missing in the totals and why, the health of the collector, routers and their interfaces, address data, users, tokens, jobs and the audit. The audit also says who searched for which host, for admins only. The graphs of a collector mark one moment together. The text at the top of a page uses the width of the screen.
- **Imports.** CSV files, the bundle of hirdir, interfaces and counters from vakr, networks from Infoblox, address lists of cloud providers, AS data, and what `flo firewall extract` takes from a Palo Alto configuration. Each one shows its plan first. An admin can save the file of a past import, change it, and import it again: flo keeps the newest 20 of each source and kind.
- **What stays, and how long.** The pages say how long past imports and the audit stay, and for how many published settings "Go back" works. Save the audit as CSV, with the filters of the page. `flo audit clear` removes its older part, for admins only, and leaves an entry that says so.
- **Names of hosts.** flo can look up the names of your own hosts, and never one from outside. This is off as shipped.
- **SNMP.** flo can ask the routers for their interfaces each day and for their counters, over v2c and v3. It is off for a router until it has a credential.
- **Command line and terminal.** `flo` answers the same questions as the pages, as a table, JSON, JSON Lines or CSV. `flo internet`, `security`, `capacity`, `usual`, `path` and `server` ask what the pages of Insight and of a server ask. `flo tui` shows the network in a terminal.
- **Below a path.** flo can stand at a path of a site that you have, such as `https://example.com/flo/`. The package has the lines for nginx.
- **Operation.** One package for Ubuntu 26.04, `flo setup`, `flo doctor`, `flo check health`, figures for Prometheus, `flo backup` and `flo restore`. `flo self-update` takes signed releases, and goes back by itself when the new one does not work.

### Additional Notes

- Infoblox, Palo Alto and SNMP are tested against made-up systems only, and no real router has sent flows yet.
- Pages that count hosts or list conversations become slow for several people at about a billion stored records. The [roadmap](docs/ROADMAP.md) has the known limits.
