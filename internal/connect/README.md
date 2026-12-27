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
| `palo-alto` | A file on this server, or a URL: the output of `flo firewall extract` | None |

A file may be packed with gzip. It has 512 MB at most, unpacked. A read ends after 10 minutes.

**Infoblox:** `{"view": "default", "fields": {"site": "Site", "organization": "Department", "tag:vlan": "VLAN"}}`. The fields are
`site`, `scope`, `class`, `organization`, `function`, and `tag:` with a key for an address tag. Without `fields`, the attribute
`Site` holds the site. The word `none` clears a value on purpose.

- flo reads networks and containers, IPv4 and IPv6. It reads no DHCP leases and no comments.
- One wrong scope or class, or two sites for one network, stops the import: the plan names the network. The last good data stay.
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

## Published servers and the NAT of a Palo Alto firewall

`ReadServers` reads the CSV `published-servers`. For a firewall, its people run this where the configuration is:

```
flo firewall extract running-config.xml
flo firewall extract running-config.xml -o json > firewall.json
```

The first shows what would leave the configuration, and the second writes it. The file holds the NAT rules in use, with the
addresses and services that they name. It holds no user, password, key, security rule, description or tag. **flo refuses a
whole configuration.** The command reads XML only, not `set` commands.

| NAT rule | What flo suggests |
|---|---|
| Destination changed to one address | A published server for each port, from the time of the extract on. Its public address has the scope `firewall-nat` |
| Static source, in both directions | The same, for all TCP and UDP ports |
| Dynamic source, or static in one direction | The scope `firewall-nat` |
| Destination spread over several servers | The scope of the public address only. Nobody can tell which server a client got |
| No translation | The scope `registered-no-nat`. Only for a rule that holds for every partner and service, between the inside and a zone that leads to the Internet, with no rule above it that translates |

These are suggestions: **a person approves them at the import.** Where two rules lead one public port to two servers, flo
takes neither. `flo firewall extract` lists all that it leaves out, with the reason.

## For flo-worker

- `New(source, client)` gives a `model.Importer`. The client knows the proxy and the company's certificate. For Infoblox the secret is the
  password.
- A list that is nil was not read. Infoblox, an address list or AS data with nothing in it is an error, and never an empty list.
  Only the file of a firewall can give one: none of its rules publishes anything then.
- `ReadServers` and `ReadFirewall` read a file that a person uploads. Ranges from a firewall always wait for a person.
- `WriteAS` writes the file for the collector (`as_file`), whatever form the source had.
