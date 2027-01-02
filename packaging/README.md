# The package

One `.deb` for Ubuntu 26.04 on amd64. `make deb` builds it in `dist/`, and `make package-test` installs it in clean containers. The guides for the people
who run flo are in [`docs/operations`](../docs/operations/install.md).

| Path | Holds |
|---|---|
| `nfpm.yaml` | What the package holds, and what it depends on |
| `build-deb.sh` | Builds the web pages and the programs, gathers the licenses, and runs nfpm |
| `systemd/` | `flo.target`, the socket for flows, one unit for each service, and the timer of the update |
| `etc/` | The users, the folders, the guard for `needrestart`, the copyright file |
| `scripts/` | What the package runs when it is installed, updated and removed |
| `config.toml` | The first `/etc/flo/config.toml`. The package never overwrites one |
| `keys/` | The keys of the repositories of PostgreSQL and ClickHouse. `flo setup` gives them to `apt` |
| `release-signers` | The keys that may sign a release of flo |
| `nginx/flo.conf` | The example of a proxy with TLS |
| `nginx/flo-path.conf` | The same below a path of a site that is there already |
| `container/` | The image for the tests: Ubuntu with systemd, and a part of the three package repositories on its disk |
| `tests/` | The tests. `run.sh` runs them all, each in a container of its own without a network |

## The tests

| Test | Shows |
|---|---|
| `install` | The guide for the installation, block by block: install, `flo setup`, who may read what, flows, a restart of `flod` without loss, nginx, remove, install again, purge |
| `trouble` | Ports that are taken, a repository that is there already, a weak password, mistakes in the settings, `flo config edit` with a yes and a no, other ports and folders, another `apt` at work, and what stops the updates of ClickHouse |
| `backup` | `flo backup` and `flo restore` on the same server, while flows arrive, and on a new one. Numbers after a restore. A server with other ports, a restore that stops half way, and the way back. A replay counts nothing twice. Files that are no backup |
| `databases` | A night: both databases take a patch and start again, and no flow is lost |
| `update` | A later package while flows arrive, and an update with a mistake in the settings |
| `demo` | `flo demo` on a new server: every page of the made-up network in a browser (`web/e2e-demo`), new traffic each minute, nothing in the real databases, and `flo demo remove` leaves nothing |
| `pilot` | The whole of flo: import a made-up network, take an hour of its flows, the same totals on the command line and on the pages, and every page in a browser for each role (`web/e2e-server`) |

- **A block of a guide with the line `<!-- test: NAME -->` before it is run word for word.** Change the guide, and the test changes.
- `packaging/tests/run.sh backup` runs one test. `KEEP=1` leaves its container.
- **On GitHub two machines share the browser tests of `demo`:** `run.sh demo-1` runs the longest one, and `run.sh demo-2` all others. Each half fills a demo of its own.
- The first build of the image fetches about 1 GB. It holds two patches of each database. When a repository drops the older one, the build stops: raise
  the version in `container/Dockerfile`, and in `tests/databases.sh`.

## Rules

- **A package that cannot finish still ends well for `apt`.** Else it would stop every other update on the server. It says `NOT FINISHED`, and what to do.
- **An update restarts `flod.service`, and never `flo-listen.socket`:** the kernel keeps what arrives in between.
- **Nothing starts on the first installation.** `flo setup` starts flo.
- **The databases are no dependencies.** `flo setup` installs them by name, so nothing that removes flo takes them.
