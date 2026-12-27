# Back up and restore

**`flo backup` saves what people made. It does not save the flows.** It writes one file with:

- the settings database: sites, routers, ranges, labels, dashboards, alerts, accounts and the audit;
- the files of `/etc/flo`, with the passwords and the keys;
- the settings that the collector uses.

The file is small, a few MB. It holds secrets, so only root can read it. **Copy it to another server:** a backup on the disk that fails
is none.

## Make one

<!-- test: backup -->
```sh
sudo flo backup
```

The file goes to `/var/backups/flo`. Name another folder after the command, such as a mounted share. flo keeps the newest 14
there: `--keep 30` keeps 30.

**Each night:** put this line in `/etc/cron.d/flo-backup`. The time is before the nightly updates of the databases.

```text
30 1 * * * root /usr/bin/flo backup /mnt/backup
```

`flo self-update` makes its own copy before each update.

## Put one back

<!-- test: restore -->
```sh
ls /var/backups/flo
sudo flo restore /var/backups/flo/flo-20260102T030405Z.tar.gz
```

1. flo checks the file: that it is whole, unchanged, and not from a newer flo.
2. It saves the state of now, for the way back, as `before-restore-....tar.gz`.
3. It stops the web pages, the API and the worker. **The collector goes on, and no flow is lost.**
4. It puts the settings, the accounts and the keys back.
5. It raises the numbers of sites, ranges and all other things above those that stored flows have. So no new site ever takes the past of
   another one.
6. It publishes the settings again, and starts what ran before.

What people changed after the backup is lost. Flows stay. Flows that arrived in between keep the site and the category that they got then.

**When it fails half way,** the message names the file of step 2: `flo restore` takes it back.

## On a new server

[Install flo](install.md) up to the end of step 3, copy the backup there, and restore it:

<!-- test: new-server -->
```sh
sudo flo restore flo-backup.tar.gz
```

Then look at the whole server with `sudo flo doctor`.

The first admin of the new installation is gone then: sign in with an account of the backup. Give the service address to the new
server, and all routers send there.

## The flows

One day of flow records can take 100 GB and more, so `flo backup` leaves them out. When you need them on another disk, use the
backup of ClickHouse itself: [`BACKUP DATABASE flo`](https://clickhouse.com/docs/operations/backup). flo has not tested that. A second server that
receives the same flows comes in a later release.

A snapshot of a virtual machine is no backup: it lies on the same disk, and going back to it loses all flows since.
