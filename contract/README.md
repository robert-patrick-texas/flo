# The contracts

What the parts of flo agree on, so that each part can be built by itself.

| Path | Holds | To change it |
|---|---|---|
| [`query.md`](query.md) | What a question about flows means: near and far, in and out, the fields, the search box | With the package `internal/query`, and `internal/model/fields.go` |
| [`flows.md`](flows.md) | Fifteen usual flows, and what each part must make of them | |
| [`csv.md`](csv.md) | The columns of each CSV file | With `internal/model/csv.go` |
| `openapi/<area>.yaml` | Every route: role, limits, errors, examples. One file for each area | Edit the YAML, then `make openapi` |
| `openapi.json` | The parts joined. Never edit it | `make openapi` |
| `clickhouse/`, `postgres/` | The tables of the two databases | Add a file with a number of your lane. Never change a file that a release has |
| [`netops/`](netops/README.md) | The exchange format that hirdir writes | Copy it again |
| `../internal/model` | The Go types between the parts, and their interfaces in `parts.go` | |
| `../internal/config/options.toml` | Every option of `/etc/flo` | Edit it, then `make config-docs` |

## Routes

- **`x-role` is the least role that a route needs:** `public`, `read-only`, `operator` or `admin`. The API and the
  tests take it from here (`contract.Routes`). Nobody writes a role down twice.
- **`x-display: true`** lets a wall screen use the route with its token.
- **A body has 1 MB at most,** unless `x-limits` says another size.
- **`x-limits`** says what else is limited beside the sizes in the schemas. A name such as `query.timeout` is an option. The API checks requests against the
  document itself, so a `maxLength` here is a limit there.
- **Every error is a `Problem`:** a fixed `code` for programs, what happened, and what to do next.
- **A list** has `items`, `total`, and `next` when there is another page.
- **A change names the `revision` that it began with.** 409 means that someone was faster.
- **`dry_run=true`** saves nothing and answers 202 with the `Effect`.
- **`enabled: false`** disables a thing. DELETE needs an admin, and is refused while something uses the thing.
- **No data is null, and never 0.** In Go such a field is a pointer.
- **Every answer with a number has `info`,** with the period, the resolution, the age and the coverage.
- An example stands beside each field. The mock API answers with them, and a test holds each answer against its schema.

An area belongs to the part of flo that serves it. That part may add to its file. A name that two areas need goes into
`common.yaml`.

## Tables

- A file has a name such as `0010_store.sql`. It runs once. Any number that is missing runs, also a lower one than
  the last, so no file may need one with a higher number.
- In ClickHouse, write `IF NOT EXISTS`: a file that stopped half way runs again from its start.
- A release only adds columns and tables to ClickHouse. The release before must still read them.
- In PostgreSQL, text that is sorted or compared has `COLLATE "C"`.

## Stand-ins for tests

- `internal/model/fake` has one for each interface, and a made-up network of 105 sites.
- `internal/mockapi` answers every route. `make mock` serves it on 127.0.0.1:8480 for the web pages. The cookie
  `flo_mock` or the header `X-Flo-Mock` sets the scene: `role=operator`, `state=empty`, `partial`, `failed`,
  `refused`, `slow` or `signed-out`, and `only=query` for one route.
- `internal/testdb` gives a test a PostgreSQL or a ClickHouse database of its own.
