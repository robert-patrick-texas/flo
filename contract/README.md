# The contracts

What the parts of flo agree on, so that each part can be built by itself.

| Path | Holds | To change it |
|---|---|---|
| [`query.md`](query.md) | What a question about flows means: near and far, in and out, the fields, the search box | With the package `internal/query`, and `internal/model/fields.go` |
| [`flows.md`](flows.md) | The usual flows, and what each part must make of them | |
| [`csv.md`](csv.md) | The columns of each CSV file | With `internal/model/csv.go` |
| `openapi/<area>.yaml` | Every route: role, limits, errors, examples. One file for each area | Edit the YAML, then `make openapi` |
| `openapi.json` | The parts joined. Never edit it | `make openapi` |
| `dashboards.json` | The built-in dashboards and the templates. flo-api, the mock API and the web pages use it | A test holds each question against the rules |
| `clickhouse/`, `postgres/` | The tables of the two databases | Add a file with the next free number. Never change a file that a release has |
| [`netops/`](netops/README.md) | The exchange format that hirdir writes | Copy it again |
| `../internal/model` | The Go types between the parts, and their interfaces in `parts.go` | |
| `../internal/model/limits.go` | The numbers by which flo judges a new router and a tunnel | The page and the API take them from here |
| `../internal/config/options.toml` | Every option of `/etc/flo` | Edit it, then `make config-docs` |

## Routes

- **`x-role` is the least role that a route needs:** `public`, `read-only`, `operator` or `admin`. The API and the
  tests take it from here (`contract.Routes`). Nobody writes a role down twice.
- **`x-display: true`** lets a wall screen use the route with its token. The token opens one dashboard, and through these routes
  it reads what a read-only account reads: it is no lock.
- **A body has 1 MB at most,** unless `x-limits` says another size.
- **`x-limits`** says what else is limited beside the sizes in the schemas. A name such as `query.timeout` is an option. The API checks requests against the
  document itself, so a `maxLength` here is a limit there.
- **Every error is a `Problem`:** a fixed `code` for programs, what happened, and what to do next. `apitypes.NotFound`, `Invalid`,
  `NotPossible` and the others in `internal/apitypes/problem.go` make the usual ones.
- **A list** has `items`, `total`, and `next` when there is another page.
- **A change names the `revision` that it began with.** 409 means that someone was faster.
- **`dry_run=true`** saves nothing and answers 202 with the `Effect`.
- **`enabled: false`** disables a thing. DELETE needs an admin, and is refused while something uses the thing.
- **No data is null, and never 0.** In Go such a field is a pointer.
- **Every answer with a number has `info`,** with the period, the resolution, the age and the coverage.
- **Every read of the flow database goes through the gate of the query layer,** also where a route has no `x-limits`: one for a
  page of Data quality, a list with figures of the past day, or a dry run. The gate holds `query.timeout`, `query.memory`,
  `query.read_records`, `query.at_once` and `query.at_once_per_account`. So each of these routes may answer 429 or 503.
- **A list of settings works while the flow database is away.** Its figures of the past day are null then. So does a dry run, with
  a warning, and the change itself.
- **A service token and root have no account** (`Me.id` is 0). They can export and share. A dashboard and an investigation belong
  to a person: 422. Limits count by account, by token, and for root (`model.Viewer.Key`).
- An example stands beside each field. The mock API answers with them, and a test holds each answer against its schema.

An area belongs to the part of flo that serves it. That part may add to its file. A name that two areas need goes into
`common.yaml`.

## Tables

- A file has a name such as `0010_store.sql`. It runs once. Any number that is missing runs, also a lower one than
  the last, so no file may need one with a higher number.
- In ClickHouse, write `IF NOT EXISTS`: a file that stopped half way runs again from its start.
- A release only adds columns and tables to ClickHouse. The release before must still read them, because an update that fails goes back to it.
- **`removed_part` lists what went before its time:** days of `flow` and of the summaries by minutes, and months of those by the hour.
  `chstore` writes a part down before it goes. Late rows can fill a piece of it again, so whoever reads such a table looks at the end of
  its last removed part first. The query layer does.
  `why` is `limit` or `person`. Host pairs have three more: `share`, they took more than `retention.pair_percent`; `age`, the day was older than
  `retention.pair_days`; and `count`, nothing went, but the time before `until` was never counted. The tunnels have `count` too. In each case the
  table is whole only from `until` on. To ask what went, choose by `why`. `removed_day` stays for the release before: `flod` takes over its days at
  each start, and nobody else reads it.
- **Two programs write to the flow database.** `flod` writes the records and most summaries. `flo-worker` writes `server_5m`, `server_1h` and `server_counted`,
  and `host_pair_1h`, `tunnel_5m`, `tunnel_1h` and `counted`. It corrects stored days too. `flod` never asks these tables which batches they hold, or it would wait for one that
  it never sent there. It does drop their old parts.
- **`counted` says how far `flo-worker` is** with Host pairs (`pairs`) and with the tunnels (`tunnels`), as `server_counted` does for the servers. `internal/tally` reads and
  writes it, and nobody writes that SQL a second time.
- **A page reads `host_pair_1h` only when its answer is the same as from the flow records.** [`query.md`](query.md#host-pairs) has the rule.
- **`internal/tunnels` says which tunnel a record outside belongs to,** once for all. `model.Settings.Tunnels` gives its table.
- **`check_limit`, `measured_refused`, `connection`, `tunnel` and `site_gateway`** are in the settings database. The first one holds only the numbers that differ from
  those that flo comes with.
- **Both rows of a flow between two servers say the same.** The top of `clickhouse/0505_servers.sql` has the three conditions that keep one of them. Every question to these
  tables needs one.
- In PostgreSQL, text that is sorted or compared has `COLLATE "C"`. A list that a person sorts by a column has `COLLATE flo_natural` instead: the order
  of the pages, in a collation that flo makes itself (`0457_order.sql`). No index has it.
- A row that PostgreSQL gives as JSON is read with `internal/pgjson`: it turns each time into UTC.

## Stand-ins for tests

- `internal/model/fake` has one for each interface that a test needs, and a made-up network of 105 sites.
- `internal/mockapi` answers every route. `make mock` serves it on 127.0.0.1:8480 for the web pages. The cookie
  `flo_mock` or the header `X-Flo-Mock` sets the scene: `role=operator`, `state=empty`, `partial`, `failed`,
  `refused`, `slow` or `signed-out`, and `only=query` for one route.
- `internal/testdb` gives a test a PostgreSQL or a ClickHouse database of its own.

## Numbers after a restore

A number in a flow record is never given to another thing. An older copy of the settings database does not know the newest
numbers, and would give them out again. So **`flo restore`, and the rollback of `flo self-update`, call `numbers.Raise`
(`internal/numbers`) before any service starts.** The rollback takes the numbers of the newer settings database first. It moves each sequence above what the flow database and the last published
settings use, also that of the enterprise servers and of the tunnels. The migrations that brought these (`postgres/0460_servers.sql`, `0470_tunnel.sql`) begin their numbers at the seconds since 2026: a release
that did not know them cannot raise them, and a way back and forward again must not give a used number to another server or tunnel. It raises the version of the settings too: `flod` takes only a newer one.

An update saves `settings.json` and the collector's last good copy beside the copy of the settings database, and a rollback puts
them back. `flod` reads settings of its own format and of the one before. The files of the spool carry a format number under the
same rule, both ways: the release before must be able to read what the new one left there.

## Who runs as whom

Each service has a system user, so that a fault in the one that reads packets from the network opens nothing else.

| Service | User | Flow database | Settings database | Only it can read |
|---|---|---|---|---|
| `flod` | `flo-collector` | writes | no access | the spool, captures |
| `flo-api` | `flo-api` | `clickhouse.read_user`: reads | member of the role `flo` | |
| `flo-worker` | `flo-worker` | writes, for rebuilds and counters | member of the role `flo` | `worker.secret_key_file` |

- The role `flo` owns the tables of the settings database. Nobody signs in as `flo`.
- **Who brings the tables to a new release:** the package does it for the settings database (`flo setup database`, as `flo-worker`, at the end of
  its installation), and `flod` for the flow database, at its start.
- All three are in the group `flo`, which can read `/etc/flo` and the published settings. `flo-api` and `flo-worker` write those,
  and the unit of `flod` allows it only to read them.
- `flod` serves `control.Socket`. root and `flo-worker` may open it, and `flo-api` may not: it could stop the collection. The socket
  has the mode 0660 and the group of its folder, `/run/flo-collector`. So `flod` and `flo-worker` are in that group, and `flo-api`
  is not.
- `flo-listen.socket` needs `ReceiveBuffer=128M` and `TriggerLimitIntervalSec=0`. An update restarts `flod.service` only: the socket
  keeps what arrives in that time.
- In ClickHouse, the user of `flod` and `flo-worker` needs all rights on the database of flo, and `SELECT` on `system.parts`,
  `system.disks`, `system.processes` and `system.detached_parts` (`chstore.Rights`). `flo setup` gives them. The package gives them again
  at each update, before a service starts.
- `clickhouse.read_user` needs `readonly = 2`, or no `readonly` and only `GRANT SELECT` on the database. With `readonly = 1` every
  question fails, because each one sets its own limits of time and memory. `SELECT` on `system.parts` (`chstore.ReaderRights`) makes the pages open
  sooner: that list says in one place what is new. ClickHouse shows in it only the parts of tables that the user may read.
- A stored secret goes through `internal/secret`: `flo-api` seals it, and only `flo-worker` opens it.
