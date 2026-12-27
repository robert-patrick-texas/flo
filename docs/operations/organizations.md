# Sites, address ranges and organizations

flo knows a host by its address. These files say which site, organization and label an address belongs to. Without them, flo counts
traffic right but cannot say whose it is.

**Import them in this order,** because each file names things of the one before:

| | File | Says |
|---|---|---|
| 1 | `sites.csv` | The places |
| 2 | `organizations.csv` | The parts of your organization, with a parent when there is one |
| 3 | `ranges.csv` | Which site, organization and use each address range has |
| 4 | `labels.csv` | Your own groups of ranges, such as "Contractors" |
| 5 | `routers.csv`, `interfaces.csv`, `circuits.csv` | [Routers](routers.md) |

The first line of each file names its columns, in any order. An empty field means "not said". [All columns](../../contract/csv.md).

## Examples

`sites.csv`:

```csv
code,name,region,kind,latitude,longitude
DC1,Data center 1,Central,gateway,41.88,-87.63
S01,Site 1,East,field,40.71,-74.01
```

`kind` is `field`, `data-center`, or `gateway`: a data center that leads to the Internet.

`organizations.csv`:

```csv
code,name,parent
OPS,Operations,
OPS-FIELD,Field operations,OPS
```

`ranges.csv`:

```csv
prefix,site,scope,organization,function,tags
198.51.100.0/25,S01,private,OPS-FIELD,users,floor=2
198.51.100.128/26,S01,private,OPS-FIELD,servers,
2001:db8:1::/48,S01,registered-internal,OPS-FIELD,users,
203.0.113.0/28,DC1,firewall-nat,,,
```

- **The smallest range wins.** A /26 inside a /24 takes its own values.
- **Name IPv6 too.** Else IPv6 traffic has no site.
- **`scope` decides what is outside.** `firewall-nat` is for the public addresses of your firewall. `internet` is for a range that belongs to somebody else,
  whatever it looks like, such as a partner behind a VPN.

## Import

Look first at what a file would change, and then import it:

```sh
sudo flo import sites sites.csv --plan
sudo flo import sites sites.csv
```

- A mistake names its line, and then nothing of the file is taken.
- A file adds and changes. It removes what it does not name only with `--replace`.
- An import that would remove more than 5% of what a source has waits for an admin. An empty file or half a file cannot clear your data.

An admin can also type all of this on the web pages. When a CSV disagrees with a value that a person typed there, **the typed value stays**,
and the import names both. To take the values of the CSV, import it with `--replace-edits`.

## Other sources

hirdir, Infoblox, vakr, the file of a Palo Alto firewall and address lists of cloud providers bring data too. CSV comes first. Where Infoblox and
the firewall disagree on a range, the firewall wins. An admin can turn that around under Admin, Sources.
[Addresses](../design/addresses.md) says how flo chooses.

## Watched and threat ranges

A row with `watched` or `threat` in the column `class` goes to the page Security. Only operators and admins see this class and its reason. For a
read-only account the range does not exist, and no total tells. That holds while the row has only `prefix`, `class`, `reason` and `expires`. When it gives
a site, a scope or another fact too, everybody sees the range, without the class. The import names such ranges.

## See what is missing

Data quality lists the ranges of your own that no row names, with their traffic. Begin with the largest one.
