# Screens

What the web interface shows, page by page. The private prototype is the model for layout
and behavior; this page says what the product keeps, changes and adds. No code is copied
from the prototype.

## What the prototype settled

- **One selection drives everything.** It stays in place from page to page.
- **A search box and pickers on top,** then the direction and time controls, then a time
  slider that shows the whole period.
- **A headline that is an answer,** such as "Site 01: 28% of traffic is backup".
- **Inbound above the line, outbound below,** on one scale. Two charts is the other choice.
- **Click to narrow, one step back to undo.** The clicked chart does not move.
- **Every chart has its numbers behind it:** a table, an export, and a picture to copy.
- **Rankings keep their full list** and dim what is not selected.
- **Colors stay with their meaning** on every page.

## The frame

| Part | Holds |
|---|---|
| Header, one row | Name, pages, a bell with the number of open alerts, [Help](help.md), theme menu, account menu |
| Selection | Search; pickers for traffic group, site, data center, router, interface, label, organization, server; chips for what is chosen; Back one step; Clear all |
| Direction and time | In and out, inbound, outbound, total; who started it; period; time slider; Share |
| Note | Resolution, age of the newest data, and coverage. Always there |

On a small screen the pickers fold into one button. The prototype shows them all, which
fills a phone's first screen.

## Pages of the pilot

The header groups them: **Explore, Dashboards, Insight, Investigations, Definitions, Data
quality, Admin.** Insight and Definitions open a menu.

| Page | Shows | Who |
|---|---|---|
| **Sign in** | Name and password | Everyone |
| **Welcome** | After the first sign-in: what is set up, what is missing, and the next step. A switch to the demo network | Admins |
| **Explore** | The headline; who started what; traffic over time; what changed; map; busiest sites and hosts; who talks to what (Sankey); where the other end is; networks by application | Everyone |
| Explore, other views | Conversations with both directions and the routers that saw each one; and each chart above at full size | Everyone |
| Explore, top talkers | Eight short lists side by side for whatever is selected: volume, received, sent, packets, connections, most clients, most destinations, and what grew most. The rows are hosts, sites or applications | Everyone |
| Explore, compare | Any two periods side by side, ranked by amount and by percent | Everyone |
| **Dashboards** | Built-in ones and templates. Make, copy, change, arrange, share, go back to an earlier version, import and export. Wall displays that turn pages by themselves | Everyone sees; operators and admins make |
| **Insight: Internet and cloud** | Providers and AS numbers, each cloud's share by site, circuits to the Internet, [by which gateway](ways.md#by-which-gateway-the-field-gateway) each site goes, and the outside view beside the inside one | Everyone |
| **Insight: Relationships** | Site matrix, group to group, a graph that opens one host at a time, and the list of [Host pairs](host-pairs.md) with the hours in which two hosts talked | Everyone |
| **Insight: Security** | Contacts with threat and watched ranges and whether the block worked; the list of those ranges, to add, change and disable, each with an owner, a reason and an end date; hosts that contact many others; new destinations; rare ports; hour by weekday | Everyone; threat and watched ranges only admins and operators |
| **Insight: Capacity** | Each circuit against its rate: 95th percentile, business hours, time spent full, growth, and when it will be full, with the assumptions | Everyone |
| **Insight: Path** | The routers that carried a conversation or a site pair, each way, with the traffic seen at each. Where the traffic passed several gateways, a second panel has [the way by each of them](ways.md#by-which-gateway-the-field-gateway) a moment later | Everyone |
| **Insight: VPN and partners** | Each VPN, zero trust service and partner: the encrypted traffic outside beside what comes out inside, whether the two fit, and what each tunnel carries ([design](vpn.md)) | Everyone sees; **only admins change** |
| **Host, server, application, router, interface, site** | One page for each kind, opened from any name: what it is, who it talks to, what depends on it, what changed | Everyone |
| **Investigations** | Pinned charts with notes and a ticket number, that reopen just as they were | Everyone sees; operators and admins make |
| **Alerts**, from the bell | What is wrong now, what was, and the rules | Everyone sees; operators and admins change rules. **Alerts about threat and watched ranges: only admins and operators,** in the web, the command line and the API |
| **Definitions: Labels** | Look up an address; ranges of each label | Everyone looks; operators and admins change |
| **Definitions: Groups** | What each group includes and leaves out, with its share now | The same |
| **Definitions: Applications** | Categories in order, their rules, provider lists | The same |
| **Definitions: Tags** | Rules that mark flows on arrival, with an optional period | The same |
| **Definitions: Organizations** (new) | The list with parent, ranges and traffic; add, change, assign ranges; import and export CSV; share with no organization | Everyone sees; **only admins change** |
| **Definitions: Servers** | Each enterprise server with its addresses, how the Internet reaches each of them, the traffic of the past day and where it comes from. Grouped by site, by organization or not at all; add, change and end; the way to its page and to its traffic ([design](servers.md)) | Everyone sees; operators and admins change; **only admins delete and import** |
| **Server** | Who uses it, from which sites, what it needs, and what an outage would touch: for all of its addresses, or for one address | Everyone |
| **Definitions: Host names** | The name of each address, and whether somebody gave it, a file brought it or a name server said it; add and change; clear the looked-up ones | Everyone sees; operators and admins change; **only admins delete, import and clear** |
| **Data quality** (new) | Can I trust these numbers? See below | Everyone |
| **Admin: Collector health** | Flows a second, processor, memory, disk and its limit, spool, up to when servers are counted, and each router | Admins |
| **Admin: Routers** | Waiting senders, accept, discover, interfaces and their roles | Admins |
| **Admin: First week** | Each new router with eight checks: Good, Fix or Not known, what to type, and proposals where to measure ([design](first-week.md)) | Admins |
| **Help**, from the header | What the page answers, each section, what this person can do, and the words. `/help` lists all pages ([design](help.md)) | Everyone |
| **Admin: Jobs** | What waits or runs, what people asked for, and what failed and has not worked since. Under it one row for each kind of routine work, with its runs, its failures and the last good run | Admins |
| **Admin: Places, Address data, Sources, SNMP credentials, Users, Tokens, Settings, Disabled objects, Dashboards, Audit** | Lists, imports with a preview, conflicts between sources, and forms | Admins |

### Data quality

| Block | Shows |
|---|---|
| Headline | Such as "98.7% of site minutes are covered. 3 routers need attention" |
| Coverage | One row for each site, one cell for each hour: complete, part, none |
| Routers | Silent, losing records, wrong clock, sampled, missing a needed field, not metered where it counts, a monitor too many or a LAN without one; a site with two routers whose interfaces have no addresses |
| Interfaces with no role | Each one with its traffic, largest first, and a link to set the role |
| [Counted once](ways.md#counted-once-flo-checks-itself) | Where a conversation of the last hour counted twice or nowhere, and what mends it. An admin confirms it there |
| Unknown traffic | Enterprise addresses in no known range; share with no category; share with no organization; what enterprise addresses send from a firewall that their site does not lie behind, which does not count there; traffic at another site than its range says. What a firewall turned back after it had counted is no fault: it stands below, and the number on top leaves it out |
| In against out | Bytes that entered the network against bytes that left it |
| Imports | Last good run of each source |

## Lists of hosts, sites and servers

**Each row has all of its own traffic,** at both ends of a flow (D-77). So the number beside a host is the one on the page of that host, and data centers and their
servers stand on top on most days.

- **This holds** for Busiest hosts and Busiest sites, Rankings by Host, by Site and by Server, the map, the wall with every site, the looks Ranking, Table and Map of a
  dashboard, Top talkers, the terminal page and `flo top`.
- **A flow between two of them is in both rows,** so the rows add up to more than the total. Each list says so. In a list of servers they can also add up to less:
  traffic without a server has no row.
- **Charts of parts of a whole add up, as before:** Shares, Over time, the Sankey, the heatmap and What changed. There each flow stands at its near end.
- **With a site, a host or a label selected** both ways are the same: a list shows what is at the selected end.
- **The Internet and multicast have no row:** they are no host and no site of the enterprise.

## Lists of any length

- **A list of 500 rows or fewer is whole in the browser,** which sorts it at once and asks nothing.
- **The server sorts a longer one,** all of it and not only the rows that are loaded. "Show more" brings the next 500.
- **Both give the same order:** S2 before S10, small and capital letters as one, and what is not known last.
- **What the settings database does not hold sorts up to 5,000 rows,** such as the traffic of the past day. With more,
  flo says so and keeps the order from before.
- **Audit, versions and jobs are always newest first,** and so is a list of more than 500 imports.

## Every page handles five states

Loading, empty, partial, failed and refused. Each has its own words. Partial is the
important one: the chart shows the gap, and the note says which router was silent. A chart
never draws a gap as zero.

## Look

- **The nine shared themes,** as in vakr (D-47). Match system is the default.
- **One font for all of them,** Overpass (OFL-1.1). Federal loses its serif headings, and
  Military its narrow ones.
- **A color belongs to an application.** Bars that are not one are a neutral blue: solid is in,
  striped is out. Missing data is a gray hatch with words.
- **The font is served by flo,** not by an outside site. The page loads nothing from
  outside.
- **Chart colors come from the prototype.** Yellow, lime, cyan and gray are too faint on
  white, under 3 to 1, and get a darker shade in the light themes. Orange was too faint in
  Military and is darker too. At most eight applications have a color; each keeps its own,
  stored with it. The rest join "Other", which is never added to "Unclassified".
- **Heatmaps run from blue to red,** with ranks 1 to 5 on the highest cells. The two
  colorblind themes use blue to yellow.
- **Color never stands alone:** a pattern, a word or a sign goes with it.

## It must be a pleasure to use

- **Fast:** a click answers at once from what the page already holds. The rest fills in
  without a jump.
- **Calm:** motion is short, shows what changed, and stops when the system asks for less.
- **Dense and clear:** figures line up, units are always there, and the largest thing on the
  page is the answer.
- **Live:** the newest minute slides in. Nothing blinks.
- **Linked:** each name on every page opens that thing.
- **Words that help:** an empty page says what to do next.

## Better than the prototype

- After a click, the keyboard focus stays where it was.
- Zooming a time chart, moving the map and following a Sankey link work from the keyboard.
- Zooming in loads finer data: 1 minute where it is kept.
- "What changed" compares with the period before, the same hours yesterday or last week, or
  any other period.
- A shared link holds a short code. The server keeps the selection, so no address sits in a
  browser's history.
- A shared link never changes the groups of the person who opens it.
- Pages have their own addresses, so Back works as in any site.

## Later

The state of two servers, sign-in through a company account, and scheduled reports by mail. A right click on a graph that opens its menu,
with the flow records of the one bar, band or cell under the pointer.
