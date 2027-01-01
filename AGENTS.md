# Working on flo

Instructions for anyone, person or agent, changing this project.

## What this is

flo is a NetFlow monitoring and analytics tool, written in Go. It works beside hirdir,
vakr, sunstone and karvi, and covers what those tools don't. The work now is the pilot:
[`docs/PILOT.md`](docs/PILOT.md).

## Where things are

| Path | What it holds |
|---|---|
| [`docs/DECISIONS.md`](docs/DECISIONS.md) | The decisions, with their dates, and the open questions |
| [`docs/BUILD-PLAN.md`](docs/BUILD-PLAN.md) | The phases, and the test that ends each one |
| [`docs/PILOT.md`](docs/PILOT.md) | The scope of the work now, its tests, and what it leaves out |
| [`docs/ROADMAP.md`](docs/ROADMAP.md) | What comes after the pilot, and its known limits |
| [`docs/PHASE-0.md`](docs/PHASE-0.md) | The first use of the installed pilot: measure real routers |
| [`docs/design/`](docs/design/README.md) | The design, one file for each subject. Read only the file that the task needs |
| [`contract/`](contract/README.md) | What the parts agree on: routes, tables, the meaning of a query. Read it before you add one |
| [`docs/development/testing.md`](docs/development/testing.md) | The commands, and where each test of the pilot lives |
| `internal/model` | The types and interfaces between the parts, and their stand-ins for tests |
| `internal/` | One package for each job. Look here before you write a helper |
| `cmd/` | `flod`, `flo-api`, `flo-worker`, `flo`, and `flogen` for test traffic |
| `web/` | The web pages, in SvelteKit |
| `tools/`, `Makefile` | Checks and generators. `make help` lists them |
| `githooks/` | The commit hooks that refuse private words |
| `go.mod` | The Go module and the Go version |
| `LICENSE` | The Apache License 2.0 |

## Rules

- **Nothing real is committed:** no real host name, address, site, person or flow
  record. Examples use `example.com`, `example.net` and the documentation ranges
  `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` and `2001:db8::/32`.
- **The newest stable Go.** `go.mod` names the version. Take each new release of Go and
  of every dependency.
- **Commit and push only when the maintainer says so.** No AI attribution in commits or
  pull requests. Never force-push or rewrite pushed history.
- **Stay in the pilot.** Do not build a part of a later step, or a feature that the
  design leaves out, without the maintainer's yes.
- **Never settle a contradiction silently.** Where two design files disagree, or the code
  shows that the design is wrong, say so and propose a change. `docs/DECISIONS.md` wins
  over the design files.
- **Follow vakr** for packaging, updates, configuration and the names of commands, unless
  [`docs/design/operations.md`](docs/design/operations.md) says otherwise.
- **Text order never depends on the database's collation:** `COLLATE "C"` in PostgreSQL, and `flo_natural` for a list
  that a person sorts.
- **Tests are fast and repeatable:** a fake clock, listeners on port 0, a deadline and not a
  sleep, and never the Internet.
- **Write plainly.** Lead with the point. Short sentences, active voice. A label is a
  phrase, not a sentence.

## Code

- `make ready` passes before a push. It takes what the change needs, and says what it left out.
- `make docs` passes after a change to a document. Every Markdown file is a page of the
  [website](https://robert-patrick-texas.github.io/flo/), so each link must work there too. Link to a
  folder by its address on GitHub.
- A Go file has 400 lines at most, a function 60, a web file 300.
- Standard library first. The simplest code that does the job. One place for each thing.
- Generated files are never edited: `contract/openapi.json`, `internal/apitypes/types.gen.go`,
  `web/src/lib/api/schema.d.ts` (`make openapi`), `docs/operations/configuration.md`
  (`make config-docs`).
- Text from outside goes to a screen or a CSV through `internal/safetext`, and into SQL only as a
  parameter.

## What must always hold

- A flow record counts once, by the role of its input interface. Never add up records of
  several routers for a total. `docs/design/counting.md` has the rule.
- Every record is stored, counted or not. Raw fields are never changed.
- The parts of a record that is spread over time add up to the record exactly.
- Missing data is never zero. Every total can say how complete it is.
- An interface index is not an identity. Store the name with its dates.
- A heavy search never costs a flow. The collector goes first.
- Every queue, cache, retry, query and export has a limit.
- No secret appears in a log, an error, an API answer, a test or a command argument.

## Before the first commit in a clone

Run `git config core.hooksPath githooks` and `git config flo.requirePrivateWords true`.
The hooks read the list of private words from the folder above the repository. Never
bypass them with `--no-verify`; ask the maintainer.
