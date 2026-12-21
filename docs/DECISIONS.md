# Decisions

What was decided about flo, and when. The open questions come last.

## Decided

| ID | Decision | Date |
|---|---|---|
| D-01 | **flo is written in Go,** for fast performance. | 2026-12-20 |
| D-02 | **The license is the Apache License 2.0.** | 2026-12-20 |
| D-03 | **flo works with hirdir, vakr, sunstone and karvi.** It covers the functions that those tools don't. | 2026-12-20 |

## Open

| ID | Question |
|---|---|
| O-01 | **Which flow formats flo takes,** such as NetFlow v5 and v9, IPFIX or sFlow. |
| O-02 | **How flo is deployed.** cin is a single executable that can run alone. flo's shape is not decided. |
| O-03 | **How flo shares records with the other tools.** hirdir, vakr and sunstone exchange records in the format of [netops-contract](https://github.com/robert-patrick-texas/netops-contract). It has no flow records yet. |
