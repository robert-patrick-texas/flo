# Installing, updating and operating

**flo follows vakr 0.22.0 for installing, updating, configuring and operating.** Someone who runs vakr should already know how to run flo. This page lists what carries over, then the places where flo must differ.

**In the pilot:** everything in this table but the two-node commands and the field kit.

## What carries over

| Area | flo does the same as vakr | Phase |
| --- | --- | --- |
| Package | One signed `.deb` for Ubuntu 26.04 under `/opt/flo`, systemd services under a user for each ([list](../../contract/README.md#who-runs-as-whom)), settings in `/etc/flo`. Removing the package keeps settings and data | 1 |
| Self-update | `flo self-update` from signed GitHub releases, with a health check and automatic rollback | 1 |
| Offline and proxy | Install from files carried by hand; support for a proxy and for a company certificate | 1 |
| Settings | `flo config edit`, `validate`, `show-effective`, `upgrade` and `new-options`. A file with a mistake is never saved, and no service restarts on one | 1 |
| First run and checks | `flo setup` makes the first admin; `flo doctor` checks the host and the path to GitHub | 1 |
| Monitoring flo itself | `flo check health` for CheckMK or Nagios, and Prometheus metrics | 1 |
| Accounts | Local accounts, passwords of 15 or more characters, sessions that end after 30 idle minutes or 12 hours (what an open page asks by itself while nobody touches it is no use), no cookie: the browser keeps the sign-in in its local storage (D-29), an audit record of every change. Failed sign-ins in a row count for a name over all addresses, and each further try then waits. Networks in `auth.trusted_sources` never wait | 1 |
| API | JSON with an OpenAPI document. The web pages, `flo` and the TUI all use it. nginx or another proxy provides TLS | 1 |
| Wall displays | Read-only display tokens that expire after 30 days, so a wall screen needs no signed-in person | 2 |
| Two nodes | `flo node promote` and `demote`, and a status that shows delay | 3 |
| Field kit | One read-only command that collects an encrypted bundle for fault finding, with names replaced on request | 3 |
| Time | One time zone on every page; UTC in storage, the API and exported files | 1 |

vakr does not send alerts itself. flo does, because a traffic threshold cannot be judged by a health check.

## How self-update works

`flo self-update` runs as root and follows vakr’s order:

1. Take a lock, so two updates cannot run at once.
2. Find the newest release allowed by the channel and by `hold_version`.
3. Check the current settings. Stop here if a service would refuse them.
4. Download the package, its checksums and their signature, and verify both.
5. Stop `flo-api` and `flo-worker`, so that nothing changes any more. Back up settings, the PostgreSQL database, the published settings file and the collector's last good copy of it, and keep the current package.
6. Keep the package of the running version, for the way back.
7. Install, check the settings again with the new program, then upgrade settings and databases.
8. Check health and that each service runs again. If not, put the old version back.

The daily timer is off until someone turns it on. `--check` only reports, `--rollback` goes back. It also ends an update that stopped half way: back to the older package, or forward when there is none yet. The timer leaves alone a version that failed, and one that a person went back from. The way back starts the old collector first, and lists what is lost: changes in the database, and files of `/etc/flo`. The maintainer signs each release; an agent never does.

## Where flo must differ

- **An update must not lose flows.** Routers do not resend NetFlow. So systemd holds the listening socket open, and the kernel stores packets until the new collector reads them. A restart of the whole server still loses what arrives during it.
- **That socket needs a large buffer.** With 128 MB, a gap of 22 seconds lost nothing at 100,000 records a second, and one of 8.9 seconds at 250,000. A plain restart took 0.04 seconds. This was measured over loopback; a network card can charge more for each packet. The kernel limit `net.core.rmem_max` must be raised to match.
- **Templates on disk matter more than the buffer.** Without them, a restart at 100,000 records a second lost 5.7 million records with templates every 60 seconds, and none with them.
- **The socket unit must survive a service that fails.** Set `TriggerLimitIntervalSec=0` on the socket and `StartLimitIntervalSec=0` on the service: by default, five failed starts close the socket. A package update restarts `flod.service` only. Restarting the socket while `flod` runs fails, and leaves it closed. To stop the collector, stop the socket too: else the next packet starts it again.
- **`Timestamping=us` on the socket** gives each packet the time when it arrived. Without it, packets that waited look like a wrong clock.
- **Two databases come from other packages.** ClickHouse and PostgreSQL have their own releases. `flo self-update` never upgrades them. flo states which versions it was tested with, `flo doctor` reports any other. Unattended apt updates install fixes only; a new release line is a planned step.
- **Flow data is not backed up before an update.** It is too large, as in vakr. So each release may only add columns or tables to it, never change or remove what the previous release reads.
- **`flod` starts on the settings file of the release before.** So each release reads that format and its own. The same holds for the files of the spool, in both directions.
- **A restored PostgreSQL copy does not know the newest numbers.** A rollback and `flo restore` raise them before any service starts ([rule](../../contract/README.md#numbers-after-a-restore)).
- **It does not know either who has signed out.** So both also end all sessions in the copy, and each token that an admin ended since. The audit of the copy gets a line that says that it came back.
- **Nor does it know a rebuild that has changed records already.** Both put its job into the copy, and it ends there with the settings in force. When the copy does not have the interface or the range, the records stay as they are, and only their totals are made again.
- **A rollback also restores the PostgreSQL copy.** Labels, groups and dashboards changed after the update would be lost. flo should list them before it rolls back by hand, and in the record after an automatic rollback.
- **With two VMs, update the backup first.** Check it, switch to it, then update the other. The two versions run side by side for a while, so each release must work with the one before it.
- **The daily timer must not run on both VMs together.** With two VMs, the timer updates only the backup, and a person does the switch.

## Database updates through apt

|  | PostgreSQL | ClickHouse |
| --- | --- | --- |
| Routine updates | Minor versions, such as 19.0 to 19.1, from PostgreSQL’s own apt repository | Patches in one long-term line, such as 26.8.76 to 26.8.77 |
| Pinned | The major version, by installing `postgresql-19` and not `postgresql` | The first two numbers, by an apt preferences file that allows only `26.8.*` |
| Why | [Minor versions hold only fixes](https://www.postgresql.org/support/versioning/) | 26.8 to 26.9 is a new release that [may change behavior](https://clickhouse.com/docs/resources/support-center/knowledge-base/setup-installation/production), although it looks minor |
| Restart | The package restarts the database | The package does not. Ubuntu’s `needrestart` [restarts it after the update](https://ubuntu.com/server/docs/how-to/software/automatic-updates/) |
| Planned move | Every few years; each major version has five years of support | Once a year; each long-term line has one year of support |

**Decided December 26, 2026: updates install by themselves, through Ubuntu’s unattended upgrades.** The pins above limit what they can install.

**Tested December 26, 2026** in a clean Ubuntu 26.04 container: one night moved both databases to a newer patch, and both ran again within 5 seconds with their data. Four traps came up:

1. **An edit of ClickHouse's own `config.xml` stops its updates, and nothing fails.** flo writes only files of its own in `config.d` and `users.d`. `flo doctor` finds an edit with `dpkg --verify clickhouse-server`.
2. **`CLICKHOUSE_USER` must not be set when apt runs.** The package would give its files to that user, and the server would not start. `flo setup` and `flo self-update` run apt with a clean environment.
3. **A second line for PostgreSQL's repository, with another key path, stops all of apt.** `flo setup` uses a line that is there.
4. **`apt-get purge postgresql-19` deletes the data without a question.** flo never purges a database, and the guide says so.

- **PostgreSQL 19 comes from PostgreSQL’s own repository** (decided December 26, 2026), not Ubuntu’s version 18. The repository [supports Ubuntu 26.04](https://wiki.postgresql.org/wiki/Apt). Install `postgresql-19` by name: the plain `postgresql` package moves to version 20 when that is released, planned for [September 2027](https://www.postgresql.org/developer/roadmap/).
- **ClickHouse comes from the suite `lts`,** not `stable`. The pin stays, because the next long-term line comes to the same suite.
- **The package depends on `needrestart` and `unattended-upgrades`.** Without the first, a new ClickHouse was installed and the old one ran on.
- **The two databases are installed by name,** and are not dependencies of the package. Both signing keys are in the package, so `flo setup` downloads nothing by itself.
- **Both repositories must be added.** [Ubuntu ignores other repositories](https://ubuntu.com/server/docs/how-to/software/automatic-updates/) until they are listed for unattended upgrades. `flo setup` adds the two repositories with their signing keys, the list and the ClickHouse pin, then installs the databases. A site without Internet access needs a local mirror of both.
- **All ClickHouse patches install, not only security fixes.** No separate security channel was found. Version 26.8 currently gets a patch [almost every day](https://github.com/ClickHouse/ClickHouse/blob/master/utils/list-versions/version_date.tsv), so expect a short restart most nights.
- **Run at a fixed quiet time.** Use 03:00, after router discovery, in place of Ubuntu’s random time. Pages show no data while a database restarts. The collector keeps writing to its spool, so no flows are lost.
- **With two VMs, the backup goes first.** It updates at 03:00 and the primary at 04:00. The primary skips the night and raises a warning if the backup is not healthy.
- **Keep automatic reboots off on one VM.** A reboot stops the collector and loses flows until it is back. Kernel fixes take effect only after a reboot, so `flo check health` warns when one is waiting. With two VMs, the backup may reboot itself.
- **A pin can go stale without any error.** When ClickHouse stops supporting 26.8, about August 2027, patches simply stop. `flo check health` warns 60 days before, and also when no patch came for 30 days: they come almost daily.
- **`flo doctor` checks the whole chain:** the pin, the repository in the unattended list, the last run, and that the running version is the installed one.
- **flo’s own update never moves the pin.** A new flo release can say that it supports the next line. A person then starts the move.

Test on an Ubuntu 26.04 VM in Phase 0: a ClickHouse patch installs, restarts the service and loses no flows.

## Release tooling to copy

vakr’s `tools` and `packaging` folders hold checks for versions, documentation, dependency updates and test coverage, a signed release script, a list of included components, and tests that install, update and roll back in a clean Ubuntu container. Copy the structure and the tests. The build steps are for Python and need Go versions. Three tools can be used as they are, with their own settings file: the field kit, the release tool and the check for dependency updates.

**What is signed:** the list of checksums, not the package. So `apt install` of the file alone checks no signature. The install guide says to check the list first.

## The alternative

Publish flo in a signed apt repository and let `apt upgrade` do the work. That is less to build, and a site’s existing patching would cover it. It has no health check and no automatic rollback, and it would work differently from vakr. Keep self-update, and make sure a plain `apt install` of the same file also works, as vakr does.
