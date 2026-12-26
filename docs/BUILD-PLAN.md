# Build plan

What is built in which order. The work now is the **pilot**; its scope is in
[PILOT.md](PILOT.md). Do not start a later step before the maintainer says so.

Each step ends at a test, not a date.

**Changed December 26, 2026.** The plan was to measure first, with no storage and no web
interface. The maintainer chose a wide first build (D-23, D-25): most of the operator
functions in one version, installed early on one server, and improved from its use. Phase 0
is still the first thing done with the installed pilot: [PHASE-0.md](PHASE-0.md).

| Step | What it adds | Move on when |
|---|---|---|
| **Pilot** | One server. The collector, storage, imports, command line, text interface, web interface, alerts, package and self-update | The tests in [PILOT.md](PILOT.md) pass, and the maintainer installs it |
| 0. Measure | Nothing new. 10 to 20 routers send to the pilot, a few at first | The points in [PHASE-0.md](PHASE-0.md) are met |
| 1. Lessons | What people miss or find wrong. Traffic of a silent router filled in from the next one, once real paths are known | Operators find the cause of a real congestion event with no other flow tool |
| 2. Two servers | Backup collector, shared templates, delivery to both databases, route withdrawal; switch, promote and demote | Each failure in [resilience](design/resilience.md) is tested under load, and both databases end up with the same flows |
| 3. Depth | Archive, output to a SIEM, forecasts checked against real months, single sign-on when the other tools have it | A forecast is checked against a month of real traffic |

## How the pilot is built

| Stage | Result | Milestone |
|---|---|---|
| Foundation | Trials that answer the open questions, the look, and the contracts between the parts | Every part has a fixed contract, and the web interface has its look |
| Core | Collector, counting, storage, settings, query, test traffic, the frame of the web interface | **M1:** a simulated hour of the whole network, and every total is exact |
| Surface | API, imports, SNMP, command line, text interface, alerts, package, self-update, and the main pages | **M2:** installed from the package, used from sign-in to the cause of a planted problem |
| Reach | Internet, relationships, security, capacity, hosts and servers, path, investigations, wall displays, welcome | **M3:** every page in [screens](design/screens.md) works with real answers |
| Proof | Load, failure, security, install, look, use. Then polish | **M4:** the tests in [PILOT.md](PILOT.md) pass, or each one that does not is named |

Every stage ends with a hunt for bugs by several reviewers who did not write the code. What
they prove is fixed before the next stage starts.

**The pilot includes what two servers need,** because it is expensive to add later: the
service address, a spool that can feed more than one database, a number for each batch, the
collector's name on every record, and a node role in the settings.

## On the roadmap, with no step

- A small third server that only votes, and the three-node cluster (pattern C).
- NetBox and Nautobot connectors.
- User identity from 802.1X, RADIUS, Cisco ISE or DHCP.
- Flow logs of cloud providers.
- An `.rpm` package.
