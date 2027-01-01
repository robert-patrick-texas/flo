# Screenshots

**These pictures show flo 0.5.0 with its demo network, and Path shows 0.5.1.** The network is made up: `sudo flo demo` puts such a network on your
own server. Click a picture to see it in full size.

flo has nine themes. Most pictures here use Dark, and some use Energy or Federal. [One dashboard in three themes](#themes)
shows the difference.

## Dashboards

### Network today

This dashboard comes with flo. It shows the traffic now, what changed, the fullest circuits, the busiest sites and a map.
Read more in [Dashboards](../guide/dashboards.md).

[![The dashboard Network today in the theme Dark](network-today.png)](network-today.png)

### On a wall

The same dashboard fills a wall screen. The pages turn by themselves.

[![The dashboard Network today on a wall screen, in the theme Dark](wall.png)](wall.png)

## Explore

Explore answers what uses the network, and who. Read more in [Explore](../guide/explore.md).

### Overview

Traffic into the sites is above the line, and traffic out of them is below it. The list beside the chart shows what changed since the day before.

[![The overview of Explore in the theme Dark](explore.png)](explore.png)

### Top talkers

Eight short lists show who has the most traffic, connections and clients. A host that belongs to a server has its name beside it. The picture shows the
first four.

[![The first four lists of Top talkers in the theme Dark](top-talkers.png)](top-talkers.png)

### Map

A larger dot is a busier site. The list beside the map counts each site with all of its own traffic. This picture uses the theme Energy.

[![The map of sites and data centers in the theme Energy](map.png)](map.png)

### Sankey

Follow the traffic from a region, through an application, to the other end. This picture uses the theme Federal.

[![The Sankey chart of regions, applications and networks in the theme Federal](sankey.png)](sankey.png)

### Heatmap

Red is the most traffic, and the numbers 1 to 5 mark the highest cells.

[![The heatmap of networks by application in the theme Dark](heatmap.png)](heatmap.png)

## Insight

Each page of Insight answers one question. Read more in [Insight](../guide/insight.md).

### Relationships

See which sites talk to each other, and how much.

[![The table of traffic from site to site in the theme Dark](relationships.png)](relationships.png)

### Host pairs

Choose a host, and see each host that it talked to, by the hour. flo keeps this for 30 days, unless you choose another time.

[![The list of host pairs of one PC in the theme Dark](host-pairs.png)](host-pairs.png)

### Ways to an outside address

See by which gateway each site reaches an address on the Internet, and by which one the answers come back. This picture uses the theme Energy.

[![The gateways to one outside address, and the sites that use them, in the theme Energy](ways.png)](ways.png)

### Path

See which routers carried the traffic between two ends, each way. This site has an Internet line of its own. So below the whole way stands the way by each gateway, with its part of the traffic.

[![The routers between a site and the outside, and the way by each gateway, in the theme Dark](path.png)](path.png)

### VPN and partners

See whether a tunnel carries what comes out of it. Here one VPN misses a part outside, people come in at a gateway that nobody named, and a backup carries the
traffic.

[![Two VPNs, a zero trust service and a partner in the theme Dark](vpn-and-partners.png)](vpn-and-partners.png)

### Security

See which hosts had contact with a threat, and whether the firewall stopped it.

[![The contacts with threats and watched ranges in the theme Dark](security.png)](security.png)

### Capacity

See how full each circuit is. This picture uses the theme Energy.

[![The circuits against their rate in the theme Energy](capacity.png)](capacity.png)

## Help on every page

Press Help, or the key `?`. It says what each section of the page shows, and what you can do there. Read more in [Help](../guide/help.md).

[![The help beside the page Capacity in the theme Dark](help.png)](help.png)

## First week

flo checks each new router for 7 days. It says Good, Fix or Not known, and for a Fix it shows what to type on the router. Read more in
[Routers](../operations/routers.md).

[![The checks of new routers in the theme Dark](first-week.png)](first-week.png)

## Servers

Give a server a name once, by its addresses and ports. flo then shows its traffic by that name. Read more in [Definitions](../guide/definitions.md#servers).

### The list

The servers stand by site. Each one says how the Internet reaches it, and how much traffic it had in the past day.

[![The list of servers by site in the theme Dark](servers.png)](servers.png)

### One server

This page puts all addresses of a server together. The upper part shows who uses it, from which sites, and for what. This picture uses the theme Energy.

[![The page of the server Backup in the theme Energy](server.png)](server.png)

## One site

Each site, router, interface and host has a page of its own. At this site most of the traffic is web browsing on its way out, and a backup runs at night.

[![The page of one field site in the theme Dark](site.png)](site.png)

## Alerts

flo looks each minute for a threat, a full circuit or a silent router. Read more in [Alerts](../guide/alerts.md).

[![Four open alerts in the theme Dark](alerts.png)](alerts.png)

## Data quality

This page tells you whether you can trust a number. Orange marks a time when a part of the data is missing. This picture uses
the theme Federal. Read more in [Data quality](../guide/quality.md).

[![The coverage of each site in the theme Federal](quality.png)](quality.png)

## Themes

These three pictures show the same dashboard at the same moment. Only the theme changes. Choose a theme with the palette in the
header. Until you do, flo follows the light or dark setting of your device.

### Dark

[![The dashboard Internet and cloud in the theme Dark](internet-dark.png)](internet-dark.png)

### Energy

[![The dashboard Internet and cloud in the theme Energy](internet-energy.png)](internet-energy.png)

### Federal

[![The dashboard Internet and cloud in the theme Federal](internet-federal.png)](internet-federal.png)
