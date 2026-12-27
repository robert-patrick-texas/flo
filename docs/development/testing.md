# Testing

`make help` lists every command. `make check` runs before each handover, and `make web-check` too when the web pages
changed.

| Command | Runs | Needs |
|---|---|---|
| `make check` | Format, vet, staticcheck, sizes, shell scripts, the contract, known faults, tests with the race detector | Go, shellcheck, the Internet for the list of known faults |
| `make test-db` | The same tests with both databases. `PKG=./internal/spool` and `RUN=TestName` choose. For two runs at once, give each a name and a port: `LANE=store PORT=19110` | PostgreSQL 19 on this host, Docker |
| `make web-check` | Types, lint, unit tests and the build of the web pages | Node.js |
| `make web-e2e` | The pages in a browser against the mock API. `E2E=start` chooses a file | Docker |
| `make e2e` | The whole of flo with generated flows | PostgreSQL, Docker |
| `make outage` | The store while ClickHouse is killed 20 times and then stops for ten minutes. `FLO_TEST_OUTAGE=1m` makes it shorter | the same |
| `make load` | Load. Hours, alone on the host | the same |
| `make package-test` | Install, update and remove in clean containers, and the pilot as a whole | Docker |
| `make pilot-test` | The pilot as a whole: install it, import a network, take an hour of its flows, and look at its pages in a browser (`web/e2e-server`) | Docker |
| `make demo-test` | The demo network on an installed flo: every page opens in three themes, each name opens its thing, and the demo goes away again (`web/e2e-demo`) | Docker |
| `make release-test` | The release tool | uv |

A test without its database is skipped, and says so. With `FLO_TEST_DB=1` it fails instead.

## Where the tests of the pilot live

[PILOT.md](../PILOT.md) names them. A place that holds no test yet has one that is skipped and says who builds it.

| ID | Place | Command |
|---|---|---|
| PT-01 Totals | `tests/e2e/totals_test.go` | `make e2e` |
| PT-02 Hard cases | `tests/e2e/cases_test.go`, one case for each file in [`testdata/scenarios`](../../testdata/scenarios/README.md), and for what `flod` measures `cmd/flod/scenarios_test.go` | `make e2e`, `make check` |
| PT-03 Load | `tests/load/rate_test.go` | `make load` |
| PT-04 Restart under load | `cmd/flod/restart_test.go`, and `tests/e2e/restart_test.go` | `make check`, `make e2e` |
| PT-05 Database away | `tests/e2e/outage_test.go`, and `internal/chstore/outage_test.go`. An empty spool folder after a restart: `TestNumbersNeverBeginAgain` in `internal/spool` | `make e2e`, `make outage`, `make check` |
| PT-06 Pages for 25 people | `tests/load/pages_test.go` | `make load` |
| PT-07 A heavy search under load | `tests/load/search_test.go` | `make load` |
| PT-08 Install to remove | `packaging/tests/`: `install`, `trouble`, `backup`, `databases` and `update`. They run the marked blocks of the guides word for word. And the numbers after a restore in `internal/numbers` | `make package-test` |
| PT-09 Security | `internal/api` (each route with each role, from the contract), fuzz tests of `internal/decode`, `internal/exporter`, `internal/capture` and `internal/imports` | `make check` |
| PT-10 Web pages | `web/e2e/`: nine themes, keyboard, three widths, five states | `make web-e2e` |
| PT-11 Against nfdump | `tests/e2e/nfdump_test.go` | `make e2e` |
| PT-12 The questions | `tests/e2e/questions_test.go` | `make e2e` |
| PT-13 Alerts | `internal/alerts`, one planted cause for each kind of rule | `make test-db` |
| PT-14 Self-update | `internal/update/pt14` in a clean container, and `internal/update` against a local server | `make package-test`, `make check` |

## Rules

- A test waits for a thing with a time limit, and never sleeps for a fixed time. For code that waits, use
  `testing/synctest`.
- Listen on port 0. A container has the network of the host with 127.0.0.1, or none. Never a Docker bridge: starting
  one disturbs the browser tests of other projects on a shared host.
- Test addresses: `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`, and `198.18.0.0/15` for made-up
  networks.
- For an important test, break the code once and see it fail.
