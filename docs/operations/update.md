# Updating flo

Two things update on this server, each in its own way:

| | Comes from | How |
|---|---|---|
| flo | Signed releases on GitHub | You run `flo self-update`, or turn on its daily timer |
| ClickHouse and PostgreSQL | The repositories of their makers | Ubuntu installs their fixes each night at 03:00, by itself |

**No flow is lost when flo restarts.** systemd holds the sockets, so the kernel keeps what arrives: about 22 seconds of it at 100,000 records a
second, and a restart takes less than one. While a database restarts, flows wait in the spool. A [restart of the server](#restart-the-server) loses flows.

## Update flo

```sh
sudo flo self-update --check
sudo flo self-update
```

The first command only says whether there is a newer release. The second one:

1. checks the settings, and stops when a service would refuse them;
2. downloads the release, and checks its signature and its checksum;
3. saves the settings database and the settings;
4. installs the release, and brings the databases to its form;
5. checks that flo works. **If it does not, the release before comes back by itself.**

Each day at 04:00 in your time zone, by itself: `sudo systemctl enable --now flo-update.timer`. It is off as shipped.

To go back by hand: `sudo flo self-update --rollback`. This also puts back the copy of the settings database, so changes that people made after the
update are lost. flo lists them first. Everybody must sign in again.

To stay below a release: `update.hold_version` in `flo config edit`.

## From a file

On a server without GitHub, carry the package there, [check it](install.md#1-get-the-package), and install it:

```sh
sudo flo backup
sudo apt-get install -y ./flo_*_amd64.deb
```

The package restarts what ran before, and starts nothing that you had stopped. There is no check afterward and no way back by itself: that is what
`flo self-update` adds. Look with `sudo flo doctor`.

**When it says `NOT FINISHED`,** the new release cannot use a settings file or the settings database. The old programs run on, and would not start again. So do not restart them:

1. Correct the cause that the message names. For a settings file: `sudo flo config edit`.
2. `sudo dpkg-reconfigure flo` finishes the installation.

After an update, `flo config new-options --since 1.2.3` lists the options that came after that release. Nothing must be done: each has a default.

## The databases

Ubuntu installs every patch of ClickHouse 26.8 and of PostgreSQL 19. ClickHouse gets one almost daily, so expect a restart of some seconds most nights at 03:00.
Pages show no numbers in that time.

- **The next line is never installed by itself.** ClickHouse stays at 26.8, and PostgreSQL at 19. A release of flo says when it is ready for the next one.
- **`flo doctor` follows the whole chain:** the pin, the list, the last night, and whether the version that runs is the one that is installed. Each part can
  fail without a word.
- **`flo check health` warns** when no patch came for 30 days, and 60 days before the line ends, about August 2027.

**Never edit `/etc/clickhouse-server/config.xml`.** The next patch that changes this file too is then left out, and Ubuntu reports success. `flo doctor` finds it.

### Take a bad patch back

```sh
v=26.8.66.20   # the version before
sudo apt-get install -y --allow-downgrades clickhouse-server=$v clickhouse-client=$v clickhouse-common-static=$v
sudo apt-mark hold clickhouse-server clickhouse-client clickhouse-common-static
```

Without the hold, the next night takes the bad patch again. `flo doctor` reminds you of the hold. End it when a later patch is there:
`sudo apt-mark unhold` with the same three names.

## Restart the server

flo never restarts the server by itself, and `flo check health` warns when Ubuntu waits for a restart. **Flows that arrive during a restart are lost:**
routers do not send them again. Choose a quiet time.
