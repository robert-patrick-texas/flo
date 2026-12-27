# Connectors

What flo reads from other systems and files about addresses. A connector only reads. `flo-worker` compares what it gives
with what is there, shows the plan and publishes it. **Every connector is tested against made-up answers.** The readers of the
address lists of Microsoft 365, AWS, Google and Cloudflare, and of iptoasn.com, also read the real files once, on 2026-12-26. Infoblox and
Palo Alto wait for the first use in a network.

## Sources and their options

`New` takes a row of the table `source`. An option that a kind does not have is refused.

| Kind | Address | Options |
|---|---|---|
| `infoblox` | `https://infoblox.example.com`. https only, with a user and a password. Use an account that can only read | `view`: the network view, `default` if it is missing. `fields`: which extensible attribute holds what |
| `provider` | Empty: the address where the provider publishes the list. Else a URL, or a file on this server | `list`: `microsoft-365`, `azure`, `aws`, `google`, `cloudflare` or `plain` |
| `as-data` | A URL, or a file on this server | None |

A list or AS data behind a sign-in: with a user, flo sends the secret as a password (HTTP Basic), and without one as a token (Bearer). It
goes over https only, and to no other address. A token in the address works too, but every admin can read it there.

A path names a file of its own: flo refuses a pipe, a folder, and all of `/etc/flo`. A file may be packed with gzip. AS data has 512 MB at most, unpacked, and an address list 32 MB and 100,000 ranges. A read ends after
10 minutes. Infoblox stands inside the enterprise, so flo asks it without the proxy of `network.https_proxy`.

**A firewall is no source that runs on a schedule.** A person approves what its rules suggest, so `New` refuses the kind `palo-alto`.

**Infoblox:** `{"view": "default", "fields": {"site": "Site", "organization": "Department", "tag:vlan": "VLAN"}}`. The fields are
`site`, `scope`, `class`, `organization`, `function`, and `tag:` with a key for an address tag. Without `fields`, the attribute
`Site` holds the site. The word `none` clears a value on purpose.

- flo reads networks and containers, IPv4 and IPv6. It reads no DHCP leases and no comments.
- One wrong scope or class, or two sites for one network, stops the import: the plan names the network. The last good data stay.
- An attribute of `fields` that no network has stops it too. It has another name in Infoblox, or a typing mistake.
- The classes `watched` and `threat` are refused. Many people can read Infoblox, and a read-only account of flo must not learn them.

**Address lists**

| List | Makes | Published at |
|---|---|---|
| `microsoft-365` | Microsoft 365, and Microsoft Teams alone | [Web service](https://learn.microsoft.com/en-us/microsoft-365/enterprise/microsoft-365-ip-web-service) of Microsoft. It changes once a month, so read it once a day |
| `azure` | Microsoft Azure | [A file with a new name each week](https://www.microsoft.com/en-us/download/details.aspx?id=56519). Download it, and give its path |
| `aws` | AWS | [ip-ranges.json](https://docs.aws.amazon.com/vpc/latest/userguide/aws-ip-ranges.html) |
| `google` | Google Cloud, and the rest of Google | `goog.json` and `cloud.json`, [described here](https://knowledge.workspace.google.com/admin/security/obtain-google-ip-address-ranges). Both must be in one folder |
| `cloudflare` | Cloudflare | [Its API](https://developers.cloudflare.com/api/resources/ips/methods/list/), or the answer saved as a file |
| `plain` | One list with the name of the source | One range on each line. What follows `#` is a comment |

- **An address has one provider.** What two lists of one source share goes to the smaller one. A rule for all of Microsoft 365
  names both lists.
- **An empty or a broken list is an error,** and the last good one stays.

## AS data

It says which AS number announces an address outside. flo comes without any, because each free source has terms of its own. We read
the terms on 2026-12-26. Read them again before you choose.

| Source | License | What it asks of you | flo reads it |
|---|---|---|---|
| [iptoasn.com](https://iptoasn.com/), `ip2asn-combined.tsv.gz` | Public domain (PDDL 1.0) | Nothing | **Yes, as it comes** |
| [DB-IP ASN Lite](https://db-ip.com/db/download/ip-to-asn-lite) | CC BY 4.0 | A link to DB-IP.com on each page that shows the data | As a CSV with the columns of flo |
| [IPinfo Lite](https://ipinfo.io/developers/ipinfo-lite-database) | CC BY-SA 4.0 | A link to IPinfo, an account, and the same license for what you make from it | The same |
| [GeoLite ASN](https://www.maxmind.com/en/geolite2/eula) of MaxMind | Its own agreement | An account, a credit, and old copies destroyed within 30 days | The same |
| [RouteViews prefix to AS](https://www.caida.org/catalog/datasets/routeviews-prefix2as/) of CAIDA | Its own agreement | Agree first, cite the data, and report what you publish | The same |

**Use iptoasn.com.** flo shows AS names on many pages and puts no credit on them, so a source that asks for one needs a change of flo
first. The columns of flo are `prefix`, `as` and `name` ([csv.md](../../contract/csv.md)).

## The NAT rules of a Palo Alto firewall

The people of the firewall run this where the configuration is:

```
flo firewall extract running-config.xml
flo firewall extract running-config.xml -o json > firewall.json
```

The first shows the rules as a table, with the first two of a long list. The second writes the file for flo, with every list in full. The
file holds the NAT rules in use, with their names and zones and the addresses and services that they name. It holds no user, password,
key, security rule, description or tag. **flo refuses a whole configuration.** The command reads XML only, not `set` commands.

| NAT rule | What flo suggests |
|---|---|
| Destination changed to one address | A published server for each port, from the time of the extract on. Its public address has the scope `firewall-nat` |
| Static source, in both directions | The same, for all TCP and UDP ports |
| Dynamic source with its fallback, or static in one direction | The scope `firewall-nat` |
| Destination spread over several servers | The scope of the public address, with the name of the rule as its function. Nobody can tell which server a client got |
| No translation | The scope `registered-no-nat`. Only for a rule that holds for every partner and service, between the inside and a zone that leads to the Internet, with no rule above it that translates a part of the range |

These are suggestions: **a person approves them at the import.** `flo firewall extract` lists all that it leaves out, with the reason.

**The first rule that matches decides,** as on the firewall. flo names a server only where that is true for every client:

- A rule above takes its ports, also one that flo cannot use: a server by name, several servers, or no translation. A rule for all
  ports below it names no server for that protocol, because flo keeps either one port or all ports of an address.
- A rule for some clients only names no server. Add it by hand, if you want it.
- A rule that only zones inside can match publishes nothing. A zone leads to the Internet where users get a public address
  behind it, or where a rule has it as the source and the destination.
- Two firewalls have no order. Where they lead one public port to two servers, flo takes neither.

**Panorama:** a device group gets the shared rules and those of its parents, in the order of Panorama. flo finds the parents in the part
`readonly` of the configuration. Without that part, it takes each group as one without a parent.

## For flo-worker

- `New(source, client)` gives a `model.Importer`. The client knows the proxy and the company's certificate. For Infoblox the secret is the
  password.
- A list that is nil was not read. Infoblox, an address list or AS data with nothing in it is an error, and never an empty list.
  Only the file of a firewall can give one: none of its rules publishes anything then.
- `ReadFirewall` reads the file that a person uploads, for a minute at most. It refuses a file without its time.
- The CSV of published servers is read by package `imports`, as all files of `flo import`.
