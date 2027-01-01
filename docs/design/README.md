# Design

[DECISIONS.md](../DECISIONS.md) wins where it and a file here disagree. [PILOT.md](../PILOT.md) sets the scope of the work now: phase numbers in the files here come from the first plan and set none. Values marked [ESTIMATE] are not measured yet.

The exact forms of routes, tables and queries are in [`contract/`](../../contract/README.md).

| File | Read it for |
|---|---|
| [requirements.md](requirements.md) | The questions flo must answer, requirements with IDs, acceptance targets |
| [data-model.md](data-model.md) | What is stored, when each fact is added, summaries, interface roles, organizations |
| [screens.md](screens.md) | The pages, what each one shows, who may use it |
| [counting.md](counting.md) | How each flow counts once, interface roles, address scopes |
| [architecture.md](architecture.md) | The parts chosen, sizing, retention |
| [components.md](components.md) | The collector, CLI, API, web interface and worker; routers, sites, users, dashboards, sharing and export |
| [servers.md](servers.md) | Enterprise servers: what one is, which flow belongs to it, who counts it and when, public addresses with and without NAT |
| [ways.md](ways.md) | Several gateways and joined data centers: the rule, how flo checks that each packet counts once, and by which gateway traffic goes |
| [vpn.md](vpn.md) | VPNs, zero trust services and partners: the encrypted traffic outside beside what comes out inside |
| [host-pairs.md](host-pairs.md) | Who talked to whom by the hour: who counts it, how much room it takes, and which page reads it |
| [first-week.md](first-week.md) | The checks of a new router, the proposals where to measure, and the limits that an admin can change |
| [help.md](help.md) | The help inside flo, and the rule for plain words |
| [addresses.md](addresses.md) | Ranked sources, labels, traffic groups, application categories, tags, disabling and deleting |
| [resilience.md](resilience.md) | One, two or three VMs; anycast; where flo can run; containers |
| [operations.md](operations.md) | The package, self-update, database updates |
| [integrations.md](integrations.md) | hirdir, vakr and sunstone |
