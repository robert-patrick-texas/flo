# CSV files

flo reads and writes these files. `flo import <kind> <file> --plan` shows what a file would change. The first line names
the columns, in any order. Columns in bold must be there. An empty field means "not said", and never "clear this".

- UTF-8, with a comma between fields. Lines that begin with `#` are left out.
- A mistake names its line, and nothing of the file is taken.
- Things name each other by code or name: a site by its code, a router by its name.
- A file adds and changes. It removes what it does not name only with `--replace`. A server that a file brought is then ended and not
  deleted, so older traffic keeps its name. A connection that a file brought is deleted. With `--replace`, each of the files `servers` and `published-servers` also ends what the other one
  brought. So keep all servers in `servers`: `flo import download servers` writes them with their public addresses.
- Text that begins with `=`, `+`, `-` or `@` gets an apostrophe in a file that flo writes, and so does a line that would begin with
  `#`. An import takes it off again.

| File | Columns |
|---|---|
| `sites` | **`code`**, `name`, `region`, `kind`, `latitude`, `longitude`, `behind` |
| `routers` | **`name`**, **`address`**, **`site`**, `location`, `position`, `interfaces_from` |
| `interfaces` | **`router`**, **`name`**, `index`, `description`, `speed`, `role`, `class`, `addresses`, `measured`, `only_sites` |
| `circuits` | **`name`**, **`router`**, **`interface`**, **`rate_in`**, **`rate_out`**, `carrier`, `backup`, `internet` |
| `ranges` | **`prefix`**, `site`, `scope`, `class`, `organization`, `function`, `tags`, `overrule`, `expires`, `reason` |
| `organizations` | **`code`**, **`name`**, `parent` |
| `labels` | **`label`**, **`range`** |
| `published-servers` | **`application`**, **`protocol`**, **`public_address`**, **`public_port`**, **`server_address`**, **`server_port`**, `site` |
| `servers` | **`server`**, **`address`**, `protocol`, `ports`, `public`, `public_address`, `public_port` |
| `connections` | **`name`**, **`kind`**, **`outside`**, `other_end`, `ends_at`, `use`, `site`, `ranges`, `hides`, `ports` |
| `hosts` | **`address`**, **`name`** |
| `as-data` | **`prefix`**, **`as`**, `name` |

| Column | Value |
|---|---|
| `kind` of a site | `field` (the default), `data-center` or `gateway`: a data center or place that leads to the Internet. A cloud network is a site of the kind `data-center` |
| `behind` | The code of the site whose firewall this one lies behind, such as `DC1` for a DMZ or a VPN there. Several, 8 at most, have a space between them, such as `DC1 DC2` for people who come in at the nearest gateway. What comes from its addresses then [counts only where it arrives from one of these firewalls](flows.md). None of those sites lies behind another one itself. `none` takes them away. The other sites can have a later line |
| `address` of a router | The one that it sends flows from |
| `server` | The name of an enterprise server, such as `Payroll`. Rows with one name are one server, in any case of its letters. Each row is one entry of it |
| `address` of a server | One address or range inside the enterprise, IPv4 or IPv6 |
| `ports` of a server | Those of the server, for `tcp` and `udp`, with a space between them: `443 8000-8100`. Empty: all |
| `public` | How the Internet reaches it: `no` (the default), `same`: at this address, without NAT, or `other`: at the `public_address` |
| `public_address`, `public_port` in `servers` | Only for `other`, and `public_address` is needed there. An empty `public_port` is all ports, and then `ports` is empty too |
| `name` of a connection | Such as `VPN East`. Each row is one tunnel, and rows with one name are one connection, in any case of its letters. `kind`, `site`, `ranges` and `hides` are those of the connection: the first of its rows says them, and another one says the same or nothing |
| `kind` of a connection | `vpn`: people on a VPN. `zero-trust`: a service such as a secure web gateway, where the person ends in the cloud of the provider. `partner`: a tunnel to another company |
| `outside` | The addresses of the gateway or the connector here, as the Internet sees them, 16 at most, with a space between them |
| `other_end` | Outside, the other end: addresses or ranges with a space between them, or a provider list such as `provider:microsoft-365`. Empty: anybody, as for people on a VPN |
| `ends_at` | The code of the site where the tunnel ends, such as `DC1` |
| `use` | `any` (the default), `main` or `backup` |
| `site` of a connection | What comes out inside: the code of a site that lies behind the firewall. Not together with `ranges` |
| `ranges` of a connection | What comes out inside, as for a partner: addresses or ranges, with a space between them |
| `hides` | `yes` when many people stand behind one address inside. `no` is the default |
| `ports` of a tunnel | More ports of the gateway that belong to the tunnel, such as `udp/10000`, with a space between them. flo knows ESP, UDP 500, 4500, 4501 and 443, and TCP 443 |
| `address` of a host | One address, IPv4 or IPv6, also one outside. Each address stands in one row |
| `name` of a host | Letters, digits, dots, hyphens and underscores, such as `s01-ph-073.example.com`. flo keeps it in small letters. It wins over the name that a name server says. A file that flo writes has no names from a name server |
| `position` | `site-core`, `site-edge`, `hub`, `cloud-edge`, `inside` or `internet-edge` |
| `interfaces_from` | `vakr`, `snmp`, `router` or `csv`. `snmp` takes the default credential |
| `role` | `hosts`, `cloud`, `firewall`, `wan`, `router`, `tunnel`, `outside`, `unused`: [what each one means](../docs/design/data-model.md#interface-roles) |
| `measured` | `arriving` (the default) or `leaving`: whether the router measures what arrives on the interface as it arrives, or [where it leaves, on the LANs](../docs/operations/routers.md#both-directions-on-the-lans) |
| `only_sites` | For the roles `hosts` and `cloud`: the codes of the sites whose traffic enters here, 50 at most, with a space between them. What comes from another source is kept and [does not count](flows.md). Empty in a new row: any source counts. `none` takes them away |
| `speed`, `rate_in`, `rate_out` | Bits a second: a number, or `100M`, `1G`, `10G`. In is toward the site |
| `backup`, `internet` | `yes` or `no` |
| `addresses` | The interface's own, with `;` between them: IPv4, IPv6, link-local (`fe80::1`), and those that it shares with another router (HSRP, VRRP). A site with two routers needs them, or [traffic between the two counts twice](flows.md). A router that names its interfaces itself does not send them |
| `prefix`, `range` | `192.0.2.0/24`, or `192.0.2.10-192.0.2.20`, which becomes prefixes |
| `scope` | `private`, `registered-internal`, `registered-no-nat` or `firewall-nat`. Or `internet`: outside the firewall, whatever the address looks like, such as a partner's private range behind a VPN. The public address of a site's own line, or of the far end of a tunnel, is `registered-no-nat` with its `site`. A range with the scope `internet` always gets the site outside, whatever the column `site` says |
| `class` | `extranet`, `watched`, `threat` or `internal`, with `;` between them. A row with `watched` or `threat` also goes to the list of the page Security, with the name of the file as its owner. There an operator sees it |
| `tags` | `key=value`, with `;` between them |
| `overrule` | `fields` or `all`: [what it does](../docs/design/addresses.md#overruling-smaller-ranges) |
| `expires` | `2027-06-30`: the last day. It ends at midnight in the time zone of flo (`time.zone`) |
| `protocol` | `tcp`, `udp` or a number. In `servers`, empty: any |

In `ranges`, the word `none` clears a value on purpose, and in the columns `behind` of `sites` and `only_sites` of `interfaces` too.

**A row of AS data** has 64 KB at most, and an IPv4 prefix stands in its own form, not mapped to IPv6.

**AS data comes from a source, and never as a file for `flo import`:** a full table has over a million rows. `flo import as-data` reads the source now. Make a source of the kind `as-data` with a path
or a URL, 3,000,000 rows at most. The collector reads the same file beside the published settings (`as_file`).
