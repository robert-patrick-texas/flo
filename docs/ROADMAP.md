# Roadmap

What comes after the pilot. [PILOT.md](PILOT.md) says what the pilot has, and
[DECISIONS.md](DECISIONS.md) holds the open questions (O-) and the proposals (P-).
What the pilot teaches in a real network comes first, and changes this list.

## Known limits of the pilot

| Limit | Until then |
|---|---|
| Panels that count hosts or list conversations are slow at a billion stored records (O-15) | Enough for about 100 million records. Choose shorter periods |
| One server. A restart can lose flows when the buffer is too small | `flo doctor` checks the buffer. What was lost is counted and shown |
| VPN users and servers behind the firewall count nowhere (O-12) | Data quality lists them |
| Both legs of a proxied connection count (O-13) | |
| Infoblox, Palo Alto, Junos and each model of router are tested with made-up answers only | The first use proves them. [Phase 0](PHASE-0.md) says how |

## Next

1. **Measure real routers** ([Phase 0](PHASE-0.md)), and correct what they show.
2. **Decide O-15,** before many routers send.
3. **Two servers** (D-15), and the traffic of a silent router filled in from another one.
4. **Single sign-on,** and the identity of people behind an address.
5. **Other sources and targets:** NetBox, Nautobot, cloud flow logs, a SIEM.

## Smaller things that were put aside

- The chart of one circuit over time, its forecast and the graph of hosts cannot be pinned to an investigation.
- Two pages can differ a little on a 95th percentile when parts of a quarter of an hour are not known.
- The ranges, circuits and carriers have no page of their own.
- An admin has no command to remove old data while no router sends.
