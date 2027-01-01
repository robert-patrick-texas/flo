# Scenarios

Each file is a made-up network with its traffic, and the faults that it has on purpose. `flogen` plays one, and works out
what flo must show for it. All addresses are for examples and tests.

```
make build
bin/flogen send testdata/scenarios/hour.toml --out bin/hour --loopback
```

`--out` names a folder. flogen writes the settings there before it sends anything: `settings.json` for `flod`, the same
as CSV files for `flo import`, and at the end `truth.json`.

| Command | Does |
|---|---|
| `flogen files` | Writes the settings and the truth, and sends nothing |
| `flogen send` | Sends the packets over UDP, each router from its own address |
| `flogen pcap` | Writes the packets to a capture file |
| `flogen history` | Writes days of flows into an empty ClickHouse, for tests of the pages. `--database` names it: never the one that flo uses |

- **As fast as it can, or live.** Without `--now`, a scenario is sent at `--rate` records a second, whatever its own time
  is. Then `flod` needs `collector.clock = "traffic"`. With `--now` it begins with this minute and takes as long as it says.
- **The last packet** of a run for the clock `traffic` holds only a template, and comes 4 minutes after the last flow, so that
  `flod` closes the last minutes.
- **`--loopback`** gives the routers addresses in `127.0.0.0/8`, so that one host can send as each of them.

## The files

| Name | Holds |
|---|---|
| `hour`, `day` | The whole network: 5 data centers, 100 sites, 128 routers |
| `import` | The hour without what no CSV file brings: address lists of providers, and a group and a rule that use them |
| `flow-01` to `flow-38` | The flows of [`contract/flows.md`](../../contract/flows.md), each in IPv4 and in IPv6 |
| `flow-in-time` | Its last example: one transfer in two records and three minutes |
| `case-*` | The hard cases of [the requirements](../../docs/design/requirements.md#test-flows-with-a-known-answer) |
| `case-lans`, `case-lans-mute` | Sites whose routers measure both directions on their LANs. In the second one nobody turned on what leaves by them, so the answers of the Internet are missing |
| `case-outage` | Steady traffic. The test itself stops the database, or changes to a backup collector |
| `load-steady`, `load-burst` | 100,000 records a second, and 250,000 for 16 minutes |
| `history` | The hour that `flogen history` repeats: 250 sites |

**The rate of random traffic** holds from the second minute on. Conversations that began before the scenario are in it from
its first second, with the part that is left of them. The first minute of the scenario, or of a burst, has about a tenth less.
The last second has more: all that is still open ends there, with the part that has passed. So `load-burst` has 15 full
minutes at 250,000, from minute 5 to 19. After a burst its long conversations go on, and the rate falls over some minutes.

## The truth

- **It comes from the conversations,** and never from the records sent. The tests of `internal/flogen` work each total out
  a second time, from the packets and the roles, and hold the two against each other.
- **`total` is what the network carried.** Where a scenario takes something away on purpose, flo shows less:
  `sent[].missing` has the exact difference, for lost packets, for a sampled router, and for a router or a role that flo
  does not know. `truth.MustShow` works out what is left.
- **`sent`** counts each packet once. On the wire there are `packets` and `copied` together.
- **`expect`** says what flo must report beside the numbers. An empty `kind` has no event: only the share, or nothing.
- **A minute may differ** by one byte and one packet for each record that touches it.

## The network

The last digit of a site's number says what it has. Every site has users, phones, servers and contractors.

| Site | Has |
|---|---|
| S01, S11 and so on | A second router on the same user LAN |
| S02, S12 | A tunnel over the WAN, and a backup tunnel over the Internet |
| S05, S15 | A line of its own to the Internet |
| S10, S20 | A core router behind the edge router |
| S99, S199 | No router in flo. Nothing counts what it sends |
| DC1, DC2 | A hub, an inside router, two Internet edge routers, and a cloud edge router |
| DC3 to DC5 | A hub |
| S06, or each site in `lans` under `[network]` | Two LANs that its router measures in both directions, and a tunnel and a line to the Internet that it does not measure. Its servers are on the second LAN. Without `lans`, S06 is like S03 |
| DMZ1, VPN1, DMZ2, VPN2 | Only with `behind = true` under `[network]`. No router: they lie behind the firewall of DC1 or DC2 |
| POOL1 | Only with `ways = true` under `[network]`. The people of a service, behind the firewalls of DC1 and DC2. Then the servers of all data centers are on one network too, and CLOUD1 has a second edge router at DC2 |
| VPN1, VPN2, ACCESS | Only with `tunnels` under `[network]`: people on two VPNs, and those of a zero trust service. Outside, the Internet routers see their encrypted packets, and those of the partner, too. `"right"` has all of it in the settings as it is, and `"wrong"` with two mistakes that the page VPN and partners finds: `internal/flogen/outer.go`. The people of ACCESS come in at DC1, and those of `ACCESS-WEST` at DC2 |
| CLOUD1, CLOUD2 | A cloud network behind DC1 or DC2. The cloud edge router belongs to this site |

## Write one

A named flow has a client, a server and what each of them sends:

```toml
[[flow]]
from = "S01 users 3"        # or "VPN1 users 3", "internet 5", "partner 1", "threat 1", "unknown 1"
to = "DC1 servers 1"        # or "DMZ1 servers 1", "multicast 1"
app = "web"                 # a word of internal/flogen/apps.go
start = 5                   # seconds
length = 8
bytes = 6000
packets = 10
reply_bytes = 90000         # without them, the server says nothing. Without bytes, there is only the answer
reply_packets = 90
via = ["second"]            # second, over-lan, backup, inet2, across, line, published
```

With `ways = true`, `via` can name the data centers that the flow crosses, and the network between each two: `via = ["DC1", "servers", "DC2"]`. That network is
`servers`, `wan` or `cloud`. `reply_via` does the same for the answer.

A way that the two ends do not have is refused, and so is a flow that no router sees. A flow with `count` has so many
conversations, each one a second after the one before it.

`[traffic]` makes conversations at random, `[[router]]` changes the timeouts, the format or the number of domains of one
router, or has it report as Juniper routers do (`full`), and `[[fault]]` plants a fault. A fault can have `from` and `to`, in seconds. Some kinds last for the whole scenario, and flogen
says so when they have a time. `internal/flogen/scenario.go` and `fault.go` have every field.
