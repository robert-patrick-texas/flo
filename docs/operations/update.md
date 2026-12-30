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

As shipped, `update.channel` is `stable`: flo takes full releases only. With `prerelease` it takes release candidates too, such as 1.2.3-rc.1. Use that on a
test server.

Each day at 04:00 in your time zone, by itself: `sudo systemctl enable --now flo-update.timer`. It is off as shipped.
`flo check health` warns when an update failed, and when the timer has reached no GitHub for two days.

To go back by hand: `sudo flo self-update --rollback`. This also puts back the copy of the settings database, so changes that people made after the
update are lost. flo lists them first, and says when `flo audit clear` has made that list incomplete. Everybody must sign in again. A correction of stored flows that has begun goes on, with the older settings.

**There is no way back to 0.2.0 or older.** Those versions do not know how flo keeps its data now, so `--rollback` refuses and changes nothing. An update that fails still goes
back by itself. When it could not, because flo had no package of the older version, give flo that package: then `--rollback` works. To keep a second way, run `sudo flo backup` before the update: on a new server with the older version, `flo restore` brings the settings back, and no flows.

To stay below a release: `update.hold_version` in `flo config edit`.

## From a file

On a server without GitHub, carry the package there with `SHA256SUMS` and `SHA256SUMS.sig` of the same release:

```sh
sudo flo self-update --file flo_1.2.3_amd64.deb --sums SHA256SUMS --sig SHA256SUMS.sig
```

This does all that an update from GitHub does: it checks the signature, saves the settings, checks that flo works, and goes back by itself when it does not.

**The first time, give flo the package of the installed release before the new one.** `apt` installed it, so flo has no copy, and could not go back:

```sh
sudo flo self-update --file flo_1.2.2_amd64.deb --sums SHA256SUMS --sig SHA256SUMS.sig   # the three files of the installed release
```

This installs the same release again and keeps its package. From then on flo keeps each package by itself. Without this step flo says that it cannot go back, and
asks. With `--yes` it refuses.

**`apt-get install` works too,** and is the second choice: it checks no signature, does not look at flo afterward, and has no way back by itself. Run `sudo flo backup`
before it, and `sudo flo doctor` after it. The package restarts what ran before, and starts nothing that you had stopped.

To go back after that, install the older package, and restore the backup from before. A backup of a newer flo does not work, and `flo setup` cannot repair the database:

```sh
sudo apt-get install --allow-downgrades ./flo_1.2.2_amd64.deb
sudo flo restore /var/backups/flo/flo-SERVER-20260102T030405Z.tar.gz
```

**When it says `NOT FINISHED`,** the new release cannot use a settings file or the settings database. The old programs run on, and would not start again. So do not restart them:

1. Correct the cause that the message names. For a settings file: `sudo flo config edit`.
2. `sudo dpkg-reconfigure flo` finishes the installation.

After an update, `flo config new-options --since 1.2.3` lists the options that came after that release. Nothing must be done: each has a default.

**An update turns the demo network off:** its traffic belongs to the version that made it. `sudo flo demo` makes it again, and `sudo flo demo remove` takes it from the
disk. Your own network is not touched.

## The databases

Ubuntu installs every patch of ClickHouse 26.8 and of PostgreSQL 19. ClickHouse gets one almost daily, so expect a restart of some seconds most nights at 03:00.
Pages show no numbers in that time.

- **The next line is never installed by itself.** ClickHouse stays at 26.8, and PostgreSQL at 19. A release of flo says when it is ready for the next one.
- **`flo doctor` follows the whole chain:** the pin, the list, the last night, and whether the version that runs is the one that is installed. Each part can
  fail without a word.
- **`flo check health` warns** when no patch came for 30 days, and 60 days before the line ends, about August 2027.

**Never edit `/etc/clickhouse-server/config.xml`.** The next patch that changes this file too is then left out, and Ubuntu reports success. `flo doctor` finds it.

### Take a bad patch back

<!-- test: patch-back -->
```sh
v=26.8.66.20   # the version before
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y --allow-downgrades clickhouse-server=$v clickhouse-client=$v clickhouse-common-static=$v
sudo apt-mark hold clickhouse-server clickhouse-client clickhouse-common-static
```

`DEBIAN_FRONTEND=noninteractive` is needed: else ClickHouse asks for the password of a user that flo has removed, and `apt` waits for you. Without the hold, the next night takes the bad patch again. `flo doctor` reminds you of the hold. End it when a later patch is there:
`sudo apt-mark unhold` with the same three names.

## Restart the server

flo never restarts the server by itself, and `flo check health` warns when Ubuntu waits for a restart. **Flows that arrive during a restart are lost:**
routers do not send them again. Choose a quiet time.
