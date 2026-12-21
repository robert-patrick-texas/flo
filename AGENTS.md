# Working on flo

Instructions for anyone, person or agent, changing this project.

## What this is

flo is a NetFlow monitoring and analytics tool, written in Go. It works beside hirdir,
vakr, sunstone and karvi, and covers what those tools don't. There is no code or design
yet: [`docs/DECISIONS.md`](docs/DECISIONS.md) holds what is decided and what is open.

## Where things are

| Path | What it holds |
|---|---|
| [`docs/DECISIONS.md`](docs/DECISIONS.md) | The decisions, with their dates, and the open questions |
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
