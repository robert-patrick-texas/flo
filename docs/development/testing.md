# Testing

`make help` lists every command. **`make ready` runs before each push:** it takes what your change needs, and nothing else. While you work, `make check` is enough, and
`make web-check` when the web pages changed.

| Command | Runs | Needs |
|---|---|---|
| `make ready` | [What a change needs](#what-runs-when), side by side. `LIST=1` only says what would run. `ALL=1` runs every part | all of the below |
| `make night`, `make night-speed` | [Everything](#what-runs-when), and the speed of the pages | all of the below, the Internet |
| `make lint` | `make check` without the tests | Go, shellcheck, the Internet |
| `make check` | Format, vet, staticcheck, sizes, shell scripts, the contract, known faults, tests with the race detector | Go, shellcheck, the Internet for the list of known faults |
| `make test-db` | The same tests with both databases, which it starts for itself in memory. `PKG=./internal/spool` and `RUN=TestName` choose. For two runs at once, give each a name and a port: `LANE=store PORT=19110` | The programs of PostgreSQL 19, Docker |
| `make web-check` | Types, lint, unit tests and the build of the web pages | Node.js |
| `make web-e2e` | The pages in a browser against the mock API. `E2E=start` chooses a file | Docker |
| `make e2e` | The whole of flo with generated flows: 6 minutes. ClickHouse is away for one of them. `FLO_TEST_OUTAGE=10m` makes that longer. `FLO_TEST_SLOW=1` adds the case that needs 9 minutes of real time | the same |
| `make outage` | The store while ClickHouse is killed 20 times and then stops for ten minutes. `FLO_TEST_OUTAGE=1m` makes it shorter. Then a rebuild, with a kill in each swap. Then the counts of `flo-worker`, with 20 kills. Then `TestASmallDisk`: a disk of 500 MB fills, and the oldest days go in time. It has a ClickHouse of its own, at the port after `PORT` | the same |
| `make load` | [Load](#the-load-tests). Hours, alone on the host. `RUN=TestPT06Pages` chooses | the same |
| `make load-small` | The same with a small load: 20 minutes for all of it, 3 to 9 for one test with `RUN=`. It tries the tests, and proves nothing | the same |
| `make load-pages` | Writes `tests/load/pages.json` new: what each page asks | Node.js, Docker |
| `make package-test` | Install, update and remove in clean containers, and the pilot as a whole | Docker |
| `make published-test` | The update from the newest published release to this tree, and one that fails and goes back: 8 minutes | Docker, the Internet |
| `make pilot-test` | The pilot as a whole: install it, import a network, take an hour of its flows, and look at its pages in a browser (`web/e2e-server`) | Docker |
| `make demo-test` | The demo network on an installed flo: every page opens in three themes, each name opens its thing, and the demo goes away again (`web/e2e-demo`) | Docker |
| `make release-test` | The release tool | uv |
| `make docs` | The documentation as a site, in `_site/`. It stops at a broken link | uv |
| `make docs-test` | The tool that makes the site | uv |

A test without its database is skipped, and says so. With `FLO_TEST_DB=1` it fails instead.

## What runs when

| When | What runs |
|---|---|
| While you work | `make check`, or `go test` for one package. Go takes what is unchanged from its cache |
| Before a push | `make ready`: what differs from `origin/main`, and what that reaches |
| For each push | GitHub: every check, every test with databases, every browser test, every package test |
| Each night | `make night`: everything, with the race detector and nothing from a cache. Also what GitHub does not run: end to end with ClickHouse away for ten minutes, the update from the published release, `make outage` and a small load. Then `make night-speed` alone |
| For a release | What is above, and `make e2e`, `make published-test` and `make night-speed` on the release commit |

- **No test is lost, only its hour changes.** `make ready` prints what it left out, and who runs it. What is red in the night is understood before the next release.
- **The package tests install all of flo,** so almost any change can matter to them. `make ready` runs them for the folders that are about installing and updating. For a change elsewhere GitHub runs them, after the push.
- **Go knows by itself what a change reaches.** Its cache knows each file that a test was built from or has read, such as a table in `contract/`, and the versions of the databases. It does not see
  into a program that a test starts: such a test reads `FLO_TEST_NOW`, which `make` gives anew each time. With a plain `go test`, add `-count=1`.
- **For the other parts, `tools/ready/ready.py` names the paths.** A path that stands in none of its lists, such as the `Makefile`, runs everything. Name the folder there when you add one that a browser test, a package test or
  an end-to-end test needs.
- **The databases of a test run are in memory,** and wait for no disk. So they prove nothing about a loss of power or a full disk. `make e2e`, `make outage`, `make load` and the package tests keep the
  flow database on a disk.
- **Two runs in two trees at once** need a name and ports each: `LANE=mine PORT=19900 make ready`. The night has its own.
- **A test with a database says `t.Parallel()`.** One that does not makes all others of its package wait. Where two tests would meet, give each a database of its own.

## On GitHub

A push to `main` starts three workflows, and some 20 machines share the work. `CI` has the checks, the tests with databases and the
browser tests. `Package` has `make package-test`. `Pages` publishes the documentation, and stops at a broken link.

- **The race detector is off for a push,** because it makes the Go tests up to six times slower. Each night `CI` runs with it, and `Package` runs with a test server that is made anew. On your own machine
  `make check` and `make test-db` run with it, and `RACE=` leaves it out. To run it on GitHub at once: `gh workflow run ci.yml -f race=true`.
- **A commit that changes only texts that no test reads starts `Pages` alone:** those in the first folder, in `docs/` itself, in `docs/development/` and in `docs/screenshots/`. The guides and the design start
  everything, because tests take their commands from there.
- **`tools/db-part.sh` splits the packages with databases into five parts.** A new package is in the part `others` until somebody names it elsewhere. On GitHub two machines share each of the
  parts `questions`, `storage` and `api`: the second one has all that the first one does not.

## Where the tests of the pilot live

[PILOT.md](../PILOT.md) names them. A place that holds no test yet has one that is skipped and says who builds it.

| ID | Place | Command |
|---|---|---|
| PT-01 Totals | `tests/e2e/totals_test.go` | `make e2e` |
| PT-02 Hard cases | `tests/e2e/cases_test.go`, one case for each file in [`testdata/scenarios`](../../testdata/scenarios/README.md), and for what `flod` measures `cmd/flod/scenarios_test.go`. The clock that is ahead: `FLO_TEST_SLOW=1 make e2e` | `make e2e`, `make check` |
| PT-03 Load | `tests/load/rate_test.go` | `make load` |
| PT-04 Restart under load | `TestRestartUnderLoad` in `cmd/flod/restart_test.go`: what a restart loses, with a buffer of 64 MB and with one of 1 MB. And `tests/e2e/restart_test.go`: the totals | `make check`, `make e2e` |
| PT-05 Database away | `tests/e2e/outage_test.go`, and `internal/chstore/outage_test.go`. An empty spool folder after a restart: `TestNumbersNeverBeginAgain` in `internal/spool` | `make e2e`, `make outage`, `make check` |
| PT-06 Pages for 25 people | `tests/load/pages_test.go` | `make load` |
| PT-07 A heavy search under load | `tests/load/search_test.go` | `make load` |
| PT-08 Install to remove | `packaging/tests/`: `install`, `trouble`, `backup`, `databases` and `update`. They run the marked blocks of the guides word for word. And the numbers after a restore in `internal/numbers` | `make package-test` |
| PT-09 Security | Each route with each role, sessions and the live stream: `internal/api`, `contract/routes_test.go`. Sign-in, the waits after wrong passwords, and tokens: `internal/auth`. The sign-in in the browser, and no cookie: `web/e2e/secret.spec.ts`. Rights, stored secrets and the audit: `internal/settings`. Who may read which file, and the rights of `flod`: `install` and `trouble` in `packaging/tests/`. Fuzz tests of what comes from outside: `internal/decode`, `internal/exporter`, `internal/capture`, `internal/spool`, `internal/imports`, `internal/connect` and `internal/query` | `make test-db`, `make package-test`. `make check` runs the examples of the fuzz tests. To search for longer: `go test -fuzz FuzzPacket -fuzztime 10m ./internal/decode` |
| PT-10 Web pages | `web/e2e/`: nine themes, keyboard, three widths, five states. Below a path of a site: `below.spec.ts` | `make web-e2e` |
| PT-11 Against nfdump | `tests/e2e/nfdump_test.go` | `make e2e` |
| PT-12 The questions | `tests/e2e/questions_test.go` | `make e2e` |
| PT-13 Alerts | `internal/alerts`, one planted cause for each kind of rule | `make test-db` |
| PT-14 Self-update | `internal/update/pt14` in a clean container, and `internal/update` against a local server. From the newest published release: `packaging/tests/published` | `make package-test`, `make check`, `make published-test` |

## Made-up networks that say how each packet counts

`TestEachPacketCountsOnceWithSeveralWays` sends packets through random networks with several gateways and joined data centers, and works out for each one whether it counts once. It stands in
`internal/counting`, and the networks in `internal/counting/madeup`. Run it for longer after a change of the rule:

```bash
FLO_TEST_PACKETS=1000000 go test -count 1 -run TestEachPacketCountsOnceWithSeveralWays ./internal/counting
```

## The load tests

They need the host for themselves: other work changes every number. Plan four hours for all of them, and 80 GB on the disk of
Docker: both are estimates. Each one prints its results as a table, with the processor, the memory and the disk of the machine,
and writes them to `bin/load.json`. The name of the host is in neither.

| Test | Does | Fails when |
|---|---|---|
| `TestPT03Rate/steady` | `flogen` sends 100,000 records a second for an hour, as they pass, to a `flod` of its own | A record is lost and `flod` does not say so, the spool does not empty, or a total is not the one of `flogen` |
| `TestPT03Rate/burst` | 100,000 a second, then 250,000 for 15 minutes, then 100,000 for ten minutes | The same |
| `TestPT06Pages` | 25 people open every page of `pages.json` three times, each in an order of its own, on ten days with a billion records. The next page follows as soon as the last one is there | A page fails, or 95 of 100 pages do not stay under 2 seconds |
| `TestPT07Search` | Two people search through all records of the ten days, again and again, during an hour of the steady load | A record is lost |

These make a run smaller. Without them, a run has the size of [PILOT.md](../PILOT.md).

| Variable | Usual | Meaning |
|---|---|---|
| `FLO_LOAD_RATE`, `FLO_LOAD_SECONDS` | 100000, 3600 | The steady load, of PT-03 and PT-07. Whole minutes |
| `FLO_LOAD_BURST_RATE`, `FLO_LOAD_BURST_SECONDS` | 250000, 900 | The burst. 0 seconds leave it out |
| `FLO_LOAD_HISTORY`, `FLO_LOAD_DAYS` | 1000000000, 10 | Records that are stored before PT-06 and PT-07, and their days |
| `FLO_LOAD_PEOPLE`, `FLO_LOAD_ROUNDS` | 25, 3 | People at once, and how often each opens every page |
| `FLO_LOAD_SEARCHES` | 2 | Searches at once |
| `FLO_LOAD_REPORT` | `bin/load.json` | The file for the results |
| `FLO_LOAD_DISK` | what the disks say of themselves | The kind of disk, in your words. A virtual disk does not know it |
| `FLO_TEST_KEEP=1` | not set | The databases stay with the history, and the next run uses them. `tools/ch-test.sh stop <lane>-load` and `tools/pg-test.sh stop <lane>-load` remove both servers |

- **`flogen` can be the limit too.** It says how late its packets were. When that is over a second, the test fails and
  says that the sender or the host was too slow, and not `flod`.
- **Lost records are compared router by router.** IPFIX counts records, so the two numbers must be equal. It also counts the names
  of interfaces that a router sends each minute, and a lost packet does not say what was in it: the table names these apart.
  NetFlow v9 counts packets: there the packets must be equal, and the number of records is an estimate of `flod`.
- **PT-06 stores flows all the time,** a batch every three seconds as `flod` does, and the measures of the routers once a minute. flo gives
  an answer again only while nothing new touches it: without the batches the pages would look faster than they are.
- **The history** is one hour that `flogen` sent through the real `flod`. ClickHouse then repeats it for ten days, more often in the
  afternoon than at night. So the totals are known. But every host comes back in every hour, and none is new. Nobody counts servers and Host pairs there. The pages of PT-06 do not
  need them: each period begins after the oldest flow record.
- **`pages.json`** says what each page asks, step by step. A step begins when the one before has all its answers. Edit it by
  hand, or add the page to `web/e2e-load/record.spec.ts` and run `make load-pages`.

## The speed of the counts

`flo-worker` counts each minute what every enterprise server sent and received, who talked to whom (Host pairs), and the outside of VPNs and partners. It
reads each flow record once for all three. A minute of full load, 6 million records, must take 15 seconds at most: ClickHouse reads with 4 threads, and Go
adds up with 8. `TestTheSpeedOfTheCount` measures it, on a host that does nothing else:

```bash
FLO_LOAD_COUNT=1 make test-db DISK=1 CH_CPUS=8 CH_MEMORY=8g RACE= PKG="-v ./internal/jobs/servercount" RUN=TestTheSpeedOfTheCount
```

- It stores ten minutes of made-up records and counts the last one. There are 5,000 servers, 250 sites, 200,000 hosts inside and a million outside. It prints
  the time, and the most memory that the test needed.
- Then it counts the whole hour again, first the servers, then Host pairs, then the tunnels, as the jobs `count-servers`, `count-pairs` and `count-tunnels` do
  with each stored day.
- Then it does so for the servers once more, beside 60 million other rows of that month. It prints how long new batches had to wait.
- **It is a hard case:** nearly each record gives a row of its own. With real flows many records add up to one row.
- **No count is lost or doubled by a stop:** `TestAStopBeforeEachStatement` stops the work before each statement that writes. `TestKills` kills `flo-worker`
  20 times, and `TestAServerThatIsKilledWhileFloCounts` kills ClickHouse 20 times. `make outage` runs the last one. After each stop all five tables are held
  against a plain loop over the same flows.

## Rules

- A test waits for a thing with a time limit, and never sleeps for a fixed time. For code that waits, use
  `testing/synctest`.
- Listen on port 0. A container has the network of the host with 127.0.0.1, or none. Never a Docker bridge: starting
  one disturbs the browser tests of other projects on a shared host.
- Test addresses: `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`, and `198.18.0.0/15` for made-up
  networks.
- For an important test, break the code once and see it fail.
