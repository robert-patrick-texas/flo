# Addresses, labels, groups, categories and tags

flo imports IPv4 and IPv6 ranges from several ranked sources, merges them into one versioned prefix table, and uses it to give every flow address a site, scope and class. CSV ranks highest. The scopes themselves are defined in [counting](counting.md).

**What makes public address space ours.** A site, a scope other than `internet`, or the class `internal`. A public range that has only an organization, a function or tags stays outside, because a partner has those too. Where a range has the scope `internet`, a smaller range inside it that names a site is ours again, unless the outer one overrules.

## Source ranking

Each kind of information has its own ranked list. CSV is fixed at the top and public registries at the bottom. An administrator can move everything between them up or down.

| Information | Default order, highest first |
| --- | --- |
| Addresses, tags and classes | CSV, Infoblox, hirdir, NetBox, Nautobot, then ARIN and RIPE |
| Routers and sites | CSV, hirdir, NetBox, Nautobot |
| Interface names, indexes and speeds | CSV, vakr or flo’s own SNMP polling (chosen for each router), NetBox, Nautobot |
| NAT and published servers | CSV, Palo Alto configuration, Infoblox |

**In the pilot an administrator moves one list,** that of address ranges: CSV, then the file of a Palo Alto firewall, then Infoblox. The firewall says only the scope of an address that NAT uses, and at times its function. The order of routers and sites is fixed, because no two sources bring the same field of them yet. hirdir brings no ranges.

Separate lists matter because no source is best at everything. hirdir can be the authority for which routers exist, while vakr reads current interface indexes from the routers themselves.

### How flo picks a value

1. **Field by field, not record by record.** CSV can set the owner of a range while Infoblox still supplies its site.
2. **For the same range, the higher source wins.** The losing value is kept and shown beside the winner.
3. **For nested ranges, the most specific range wins,** whatever its source. A small range from Infoblox overrides a broad CSV entry around it, unless the CSV row is marked `overrule`.
4. **Blank is not a decision.** An empty field falls through to the next source, then to the containing range. Use `none` to clear a value on purpose.
5. **Public registries describe outside addresses only.** ARIN and RIPE can name an unknown remote network. They can never relabel an enterprise range.

Example for host 192.0.2.73:

| Range | Source | Says |
| --- | --- | --- |
| 192.0.2.0/24 | CSV | owner=facilities |
| 192.0.2.0/24 | Infoblox | site=S01, owner=it |
| 192.0.2.64/26 | Infoblox | function=voice |
| **Result** |  | **site=S01, owner=facilities, function=voice** |

Changing the order can relabel thousands of ranges, so flo previews the effect before publishing. `flo explain 192.0.2.73` shows which source supplied each value.

### Overruling smaller ranges

The optional `overrule` field in a CSV row makes it win over more specific ranges from every other source. Use it to correct outdated Infoblox entries or to mask a sensitive network.

| Value | Effect on smaller ranges inside |
| --- | --- |
| Empty | None; the smaller range wins |
| `fields` | The CSV row wins for each field it fills in; other fields keep their own values |
| `all` | The CSV row replaces every field, so blank fields stay blank |

- **To mask a network, use `all`.** With `fields`, a revealing Infoblox name or tag could still show through a field the CSV left blank.
- **Masked values are restricted.** The original values, `flo explain` and the conflict list show them only to admins.
- **Masking hides labels, not traffic.** Host addresses still appear in flow records. To hide those too, restrict who can query the range.
- **Exceptions stay possible.** A more specific CSV row inside an overruling one still wins.
- **Threat and watched classes are never hidden from alerts.** An overruling row cannot silence them by accident; clearing one takes an explicit `none` on its own range.
- **Overruling rows can expire.** flo lists them all, so a temporary correction does not outlive its reason.

## Address classes

A class says how much to trust or watch a range. It is separate from scope, which describes routing and NAT.

| Class | Meaning | What flo does |
| --- | --- | --- |
| Threat | Should be blocked | Alerts on any contact and checks whether the block worked |
| Watched | High-priority surveillance | Own page, alerts, first place in lists |
| Extranet | Partners, trusted more than the open Internet | Reported apart from Internet traffic |
| Internal | Enterprise ranges | Default for enterprise prefixes |
| Internet | Everything else | Default for unknown addresses |

A range can hold more than one class; a partner can also be watched. Charts that need one class per address use the first match in the order above, so shares still add up to 100%.

### Two kinds of extranet

Contractors and other organizations at field sites connect to the internal network. Other organizations arrive through the Internet firewalls. flo keeps them apart with a tag, `connection=onsite` or `connection=firewall`.

|  | On site | Through the Internet firewalls |
| --- | --- | --- |
| Counted at | Site core or site edge, like other local users | Site for outbound, inside router for inbound |
| Identified by | Their subnet, or the router interface they connect to | Their public ranges |
| If they use a VPN to the firewall | Does not apply | List the public gateway and the inner ranges; each side of the firewall sees only one |
| Main thing to watch | Contact with enterprise systems, because no Internet firewall sits between | Contact beyond the agreed servers |

- **The smaller range identifies the exception.** A contractor range inside a site range takes the extranet class. A single contractor address inside an employee subnet, or an employee address inside a contractor subnet, gets its own row.
- **Single-address rows need fixed addresses.** Use static addresses or DHCP reservations. Otherwise the address can pass to someone else and carry the wrong label, so set an expiry date.
- **An interface can set a default class.** Use it where a partner’s own router connects to a site router, or where partner addresses overlap yours.
- **flo sees only routed traffic.** A contractor reaching an enterprise host in the same subnet never crosses a monitored router.

### Did the block work?

flo labels threats but does not block them. The firewall does. Because flows are seen on both sides of the firewall, flo can check the result by remote address, without NAT logs.

| Seen by | Likely meaning | Action |
| --- | --- | --- |
| Outside router only, inbound | Firewall stopped it | Count it |
| Inside router only, outbound | An enterprise host tried and was stopped | Investigate the host |
| Both routers | It got through | Alert at once |

This is an inference. A router that is not exporting looks the same as a successful block, so flo gives no verdict when coverage is incomplete. The last minutes are never complete: a contact that goes on keeps the verdict of the time before, and says that its last minutes are too new to tell. An alert asks when it opens, and again only when traffic comes back after it named a block. It says that the firewall stopped the contact only when that is known to the last minute. When nobody can tell, it says nothing about the firewall.

### Rules for watched and threat ranges

- **Restrict the list.** The label itself can reveal an investigation. Admins and operators see and change watched and threat ranges (D-26). Read-only accounts do not see them. Every view and every change is logged. A view is one line for each person, range and hour, whichever page showed it.
- **Nothing tells a read-only account that a range is watched** (D-32). Its totals are those of an operator. A range that is known from elsewhere, such as from the CSV or a label, shows without the class and the reason. A range that only this list names shows as the range around it. When its watch has ended, it still does. A dashboard, a panel, a link, an alert rule or a pin that names such a range, or the class itself, is not there for this account, and nothing says so. Its own links stay: to take one away would tell.
- **Search backward.** Adding a range searches stored flows for earlier contact.
- **Give entries an owner, a reason and an expiry date.** Old threat addresses get reassigned to innocent users.
- **Consider longer retention.** Flows touching threat or watched ranges are a small share, so they can outlive the 10 to 30 day limit. Settle this with the organization’s legal and records staff first.
- **Keep large feeds in the SIEM.** flo suits lists your staff curate, not millions of indicators.

## Address CSV

```csv
prefix,site,scope,class,organization,tags,overrule,expires
192.0.2.0/25,S01,private,,ops-field,function=user;region=west,,
192.0.2.128/26,S01,private,,ops-field,function=voice;region=west,fields,2027-06-30
192.0.2.192/27,DC1,private,,ops,function=restricted,all,
192.0.2.224/27,DC1,registered-no-nat,,ops,function=dns,,
198.51.100.0/26,DC1,firewall-nat,,,purpose=user-pool,,
203.0.113.64/27,,,extranet;watched,partner-a,partner=example-partner,,
203.0.113.200/32,,,threat,,reason=ticket-1234,,2027-03-31
2001:db8:42::/48,S01,registered-no-nat,,ops,region=west,,
```

Start and end addresses are accepted too, and split into prefixes automatically. Tags hold one value per key, so that a chart by one key could add up. A CSV works alone or alongside any other source.

Only `prefix` is required. A file can leave out any other column. The organization is a code from the [organization list](data-model.md#organizations).

## Network labels

A label is a name for one or more IPv4 and IPv6 ranges, such as Contractors. Operators pick labels in a search the same way they pick sites and routers. The Labels page is where they look labels up and change them.

| Task | What the page does |
| --- | --- |
| Look up | Enter an address to see its label, the range that decided it and any larger ranges around it. Enter a name to see its ranges |
| Create or edit | List ranges of either type, one per line. flo checks each one before saving |
| Import and export | A two-column CSV of label and range |
| Use | Open the label’s traffic, or select it in any search |

- **A range belongs to one label.** flo refuses a range that another label already holds. Nested ranges are allowed, and the smaller one wins.
- **Common mistakes are caught.** 192.0.2.5/25 is not a valid range start, so flo suggests 192.0.2.0/25.
- **Edits need a rank.** A label edited on this page counts as a CSV entry. If a later CSV import would replace it, flo shows both versions and asks.
- **Changes reach past traffic.** Labels are looked up when a query runs, so an edit also relabels stored flows. The page keeps a history of who changed what.
- **Editing takes a role.** Everyone can look up labels, but only operators and admins can change them. Watched and threat ranges stay restricted.

## Traffic groups

A label names address ranges. A traffic group decides what belongs together as a filter, such as Enterprise or Internet. A group describes the other end of a conversation, as seen from the selected site, router or interface.

| Group | Includes | Leaves out |
| --- | --- | --- |
| Enterprise | Data centers, WAN and field site ranges | Nothing |
| Internet | All traffic | Enterprise |
| Internet business | Cloud services, partners and other business groups | Nothing |
| Internet other | Internet | Internet business |

Internet and Internet other are calculated, so every conversation falls into Enterprise, Internet business or Internet other. Shares add up to 100%. A group can include or leave out networks, labels, address ranges and other groups. flo refuses a group that would contain itself.

- **Remote sites over the Internet are a choice.** They count as Internet until an administrator adds them to Enterprise.
- **Count a VPN once.** A router can record both the encrypted tunnel and the traffic inside it. Groups use the inside traffic. The tunnel is reported only as use of the Internet circuit.
- **A group describes who, not which circuit.** To see Enterprise traffic carried over an Internet circuit, select the Enterprise group and that interface together.
- **A shared provider network is not proof of business use.** Google’s network also carries search and video, and AWS hosts many other companies. Use the published service ranges where they exist, and application recognition from the routers where it is available.
- **Provider ranges change.** Microsoft updates its [published Microsoft 365 addresses](https://learn.microsoft.com/en-us/microsoft-365/enterprise/microsoft-365-ip-web-service) at the start of each month and gives 30 days’ notice of most additions. The background worker imports them.
- **Overlaps have an order.** For charts that need one group per conversation, Enterprise wins over Internet business, which wins over Internet other. Partners connected on site use enterprise ranges, so they count as Enterprise unless their label is left out.
- **Group changes reach past traffic.** Groups are looked up when a query runs, and each change is kept with its date and author.

## Application categories

A category says what the traffic is, such as Voice and video or File services. flo ships with a set of categories, and an organization can change, reorder, add or reset them. Rules are checked from the top and the first match wins, so each flow has exactly one category. The two directions of a conversation are separate flows, so they can land in different categories when only one is marked.

A rule can test DSCP marking, protocol and port, address range, provider list, and the application name a router reports. Every test in a rule must match. A category matches if any of its rules does.

| Category | Rule 1 | Rule 2 |
| --- | --- | --- |
| Voice and video, as shipped | Marked EF, AF41 or CS3 | None |
| Voice and video, with Teams added | Marked EF, AF41 or CS3 | UDP 3478-3481 with the Microsoft Teams media list |

- **Markings alone miss some calls.** Media can arrive unmarked, because a network on the way can remove or rewrite DSCP. The address rule catches those flows.
- **Teams signaling uses CS5, not CS3.** Microsoft [recommends](https://learn.microsoft.com/en-us/microsoftteams/qos-in-teams) EF for audio, AF41 for video, AF21 for screen sharing and CS5 for signaling. Add CS5 if signaling belongs in the category.
- **Order matters.** Voice and video must sit above Microsoft 365. Otherwise the broader Microsoft rule takes Teams media first.
- **Provider lists stay current.** Microsoft publishes [Teams media ranges](https://learn.microsoft.com/en-us/microsoft-365/enterprise/urls-and-ip-address-ranges). The worker updates the list, and an organization can add or leave out ranges without editing the published copy.
- **Upgrades never overwrite a local change.** A new release shows what differs from the built-in rule and lets an administrator accept it.
- **Categories are written on arrival.** Summaries are stored by category, so this keeps dashboards fast. A change applies to new flows.

## Flow tags

A flow tag is a mark that a rule writes on a flow when it arrives. Tag rules use the same tests as categories, plus traffic groups. A flow can carry several tags, and any search or dashboard can filter by them.

|  | Traffic group | Application category | Flow tag |
| --- | --- | --- | --- |
| Answers | Who is at the other end? | What is the traffic? | Did it match this rule when it arrived? |
| Per flow | Several | Exactly one | Any number |
| Applied | When a query runs | On arrival | On arrival |
| Effect of an edit | Past and new flows | New flows | New flows |
| Name in a search | `group:internet-business` | `app:voice-and-video` | `tag:teams-unmarked` |

- **A flow keeps the version of the settings, not the rule of each tag.** flo shows which rule chose the category of a flow. It does not show which rule put a tag on it.
- **A tag based on a group uses the group as it was on arrival.** Later edits to the group do not change the tag.
- **Duplicates get the same tags.** Each router’s record of a flow is tagged separately. DSCP can differ between routers, so the counted record decides what totals show.

### Correcting past flows

Only an administrator can change stored tags or categories, and only from the command line. The web interface has no such function.

```
flo tag rebuild teams-unmarked --from 2026-12-14 --to 2026-12-15 --dry-run
flo tag add incident-1234 --match "site:S01 port:445" --from 2026-12-14 --to 2026-12-15 --reason "Case 1234"
flo tag remove old-name --from 2026-12-01 --to 2026-12-15 --reason "Renamed"
flo category rebuild --from 2026-12-14 --to 2026-12-15 --dry-run
```

- **The worker does the job in the background,** one time slice at a time, so it can pause, resume and give way to live collection.
- **Summaries are rebuilt for the same period.** Otherwise charts and flow records would disagree.
- **Detail limits the reach.** Once the 10 to 30 days of stored flows expire, older summaries cannot be recalculated.
- **Every run is logged** with the person, reason, rule version and number of flows changed.
- **Raw fields never change.** Addresses, ports, DSCP and byte counts stay as the router sent them.

## Disable, delete and roles

Anything a person can create can also be disabled and deleted: labels, groups, categories, tags and dashboards. Disabling is the safe trial. Disable an object, wait a day or more, then delete it or enable it again.

| Action | Operator | Admin | Read-only |
| --- | --- | --- | --- |
| Create, edit, disable, enable | Yes | Yes | No |
| Delete | No | Yes | No |
| Correct past flows from the command line | No | Yes | No |

| Object | While disabled | After it is enabled again |
| --- | --- | --- |
| Tag | Hidden at once from filters, charts and exports. The collector keeps tagging | Complete history, with no gap |
| Group | Not offered as a filter. It still counts inside any group that includes it | Works for past and new flows |
| Label | Hidden, and its ranges stay reserved. A larger label around them applies | Works for past and new flows |
| Category | New flows go to the next category that matches, or to Unclassified if none does | New flows only. An admin can rebuild the gap |
| Dashboard | Hidden from readers. People who can edit it still see it | Unchanged |
| Organization | Not offered as a filter. Its ranges and what was counted stay | Unchanged |
| Source of addresses | It is not read any more. What it said last stays in use | It is read again |
| SNMP credentials | flo does not ask the routers that use them | flo asks them again. The gap stays |

- **Deleting a tag stops tagging new flows at once.** Marks already written stay in storage, unseen, until those flows expire or an admin removes them.
- **Something in use cannot be deleted.** flo refuses while another group or a tag rule depends on it, and says which one.
- **Never show a silent zero.** A dashboard panel or shared link that uses a disabled object says so.
- **Show who still uses it.** Count each attempt to use a disabled object. A day with no attempts is good evidence that it is safe to delete, though a monthly report could still need it.
- **Internet and Internet other stay on.** flo works them out from the other groups, so they cannot be changed, disabled or deleted. Enterprise and Internet business can be changed and disabled, but not deleted while Internet and Internet other use them. Built-in categories can be, and an operator or admin can restore them.
- **A tag has no time limit unless someone sets one.** An optional start and end suit an incident or a migration.

### Disabled objects report

Objects may stay disabled for months, so one report lists them all, oldest first: who disabled each one, when, what it still does and what uses it. It is on the Admin page, in the TUI and in the CLI.

- **Enable all and delete all act on the filtered list,** such as tags disabled for 30 days or more. The report is for admins only. Operators enable an object on its own page.
- **Delete all shows the list first.** It keeps anything that is still used elsewhere and says what uses it.
- **Long-term cost is small.** Disabled categories cost nothing, because their rules are skipped. Disabled tags still test every flow and store each match.

```
flo disabled list --older-than 30d
flo disabled enable --all --kind tag
flo disabled delete --all --older-than 30d --dry-run
flo disabled delete --all --older-than 30d --reason "Yearly cleanup"
```

### Changing the core groups

Operators and admins can change and disable Enterprise, Internet business, and the groups and labels they are built from. Only admins can delete them.

- **A change reaches past reports too.** Groups apply when a query runs, so editing Enterprise changes last month’s Enterprise totals for everyone.
- **Keep every version.** Log who changed a core group, when, and the rule before and after. Let anyone who can edit it restore an earlier version.
- **Show the effect before saving.** The editor shows how much traffic the new rule would match.
- **Disabling never hides traffic.** Traffic of a disabled Enterprise or Internet business shows as Not grouped in charts, so totals stay right. Internet and Internet other keep their size.
- **A small label can move traffic.** The smallest range wins, so a new label inside the Partner organization range takes those addresses out of Internet business. Warn about it when the label is saved.

### Dashboard list for admins

Admins see every dashboard from every person, including personal ones, with its owner, sharing and last opened date. They can open, disable, enable or delete any of them. Log each time an admin opens someone else’s personal dashboard.

## Connectors

| Source | What flo reads | Watch for |
| --- | --- | --- |
| Infoblox NIOS | IPv4 and IPv6 networks and containers, with [extensible attributes](https://ipam.illinois.edu/wapidoc/objects/ipv6networkcontainer.html) | A request that would return over [1,000 objects fails unless it is paged](https://ipam.illinois.edu/wapidoc/); two network views can hold the same addresses |
| hirdir and vakr | hirdir: regions, sites, locations, routers and circuits, from its exchange file. vakr: interfaces | hirdir holds no interfaces. vakr leaves out locations, and will take on the routers in steps. sunstone writes nothing that flo could read. See [integrations](integrations.md) |
| NetBox | Prefixes, sites, devices | Version 4.2 [replaced the prefix site field with a scope](https://netboxlabs.com/docs/netbox/release-notes/version-4.2), so support both |
| Nautobot | Prefixes, locations, devices | A prefix can have [several locations](https://docs.nautobot.com/projects/core/en/ltm-2.4/user-guide/core-data-model/ipam/prefix/); flo needs one site and lists the rest for review |
| ARIN and RIPE | Owner of an outside range | Look up on demand and cache. RIPE [allows normal use but can block heavy querying](https://docs.db.ripe.net/acceptable-use-policy.html). Do not plan on ARIN bulk data: it is limited to research and [not given for internal systems](https://www.arin.net/reference/research/bulkwhois/) |

- Use a read-only account for every source. Only the background worker holds the credentials.
- Map each source’s field names to flo fields in settings.
- **Remember where a value began.** If hirdir later carries Infoblox data, flo must record it as Infoblox by way of hirdir. Otherwise one Infoblox entry looks like two sources agreeing, and it could be ranked twice.

If hirdir becomes the place that merges Infoblox, network discovery and team assignments, flo can move hirdir to the top of the list and drop its own Infoblox connector.

## Published servers and NAT

A published server is an address of an [enterprise server](servers.md) that the Internet reaches at another address, by NAT. With it flo joins inbound server traffic across the firewall. This optional input accepts what `flo firewall extract` takes from a Palo Alto configuration in XML, or a CSV. The first version reads no `set` commands:

```csv
application,protocol,public_address,public_port,server_address,server_port,site
Partner portal,tcp,198.51.100.80,443,192.0.2.215,8443,DC1
Public DNS,udp,198.51.100.53,53,192.0.2.210,53,DC1
```

Each row belongs to the enterprise server with its name, and flo makes that server when there is none. Operators and admins also give a server a public address in its form, under Definitions, Servers (D-68). An
address that passes without NAT needs no row here: its server says "At this address".

The configuration supplies more than published servers:

| [NAT rule type](https://docs.paloaltonetworks.com/ngfw/help/12-1/policies/policies-nat/nat-translated-packet-tab) | What flo learns |
| --- | --- |
| Destination translation to a fixed address | Published server, with its public and internal address and port |
| Static source translation marked bidirectional | Published server in both directions |
| Dynamic source translation | Outbound user pool addresses |
| No translation | Ranges that pass without NAT. For a global IPv6 range that is what flo takes anyway; for one that a rule translates it suggests `registered-internal` |
| Destination translation across several servers | Application name only; the server chosen for each session is unknown |

- **Propose, then review.** Palo Alto applies [the first rule that matches, from the top down](https://docs.paloaltonetworks.com/ngfw/networking/nat/nat-policy-rules), and rules can depend on zone and destination. flo suggests scopes from them, and a person approves.
- **Do not collect the whole configuration.** It can contain password hashes, keys and security policy. Give the firewall team `flo firewall extract`, which runs on their machine and outputs only addresses, services and NAT rules.
- **Ask for the effective configuration.** Where Panorama manages the firewalls, some rules may exist only there.
- **Keep dates.** Mappings change, so each import applies from its own date and older flows keep the older mapping.

## Applying a change

1. The worker reads each source on its own schedule, hourly to start, or when someone uploads a file.
2. It checks the data and shows what will be added, changed and removed.
3. Routine changes publish automatically. A sync that would remove more than 5% of a source’s ranges, or empty a site, stops for approval. Set that limit from experience.
4. Collectors load the new version without a restart. If a source is down, its last good data stays in use.

Each flow record stores its site, scope, class, prefix and table version when it arrives. Address tags, which come from the CSV or IPAM, are not stored with a flow. In the pilot flo shows them, and the function, with the range only: no search or chart uses them yet ([O-14](../DECISIONS.md#open)). Flow tags are different: they are written on arrival. A site change therefore applies from that point on. The backward search covers new threat and watched ranges.

Totals barely depend on this data. Counting follows interface roles, so a wrong prefix puts traffic under the wrong site but does not double it. The exception is firewall-facing service interfaces, where scope decides whether a source is outside the enterprise.

## Checks this makes possible

- **Sources disagree:** every conflict is listed with both values, even though ranking has already picked one. Masked values stay hidden from everyone but admins.
- **Traffic from unassigned enterprise space:** the address belongs to an enterprise range, but no specific prefix covers it.
- **Site mismatch:** an address labeled Site 01 enters the network at a Site 02 router. Either the address data is wrong or the source is spoofed.
- **Internal-only range seen at the Internet edge:** a NAT gap, route leak or spoofing.
- **Enterprise range classed as threat:** almost always a mistake, so it needs a second approval.
- **Prefix with no traffic for the whole retention period:** a candidate for reclaiming. Only sites with working coverage count.

## Build order

| Build phase | Sources and features |
| --- | --- |
| 1 | CSV, Infoblox, hirdir routers and sites, ranking, scopes and classes |
| 2 | Published servers from CSV and Palo Alto, ARIN and RIPE lookups, threat and watched pages |
| 4 | Alerts on classes |

Future roadmap: NetBox and Nautobot connectors, and identity from 802.1X, RADIUS, Cisco ISE and Infoblox DHCP. The Infoblox connector reads networks and attributes only, not DHCP leases. Until then flo identifies addresses and ranges, not people.

An alternative is to let hirdir do all the merging and give flo one finished feed. That is cleaner long term, but flo would wait on hirdir work that is not planned yet. Building the importer and ranking as a separate Go package keeps that move open.
