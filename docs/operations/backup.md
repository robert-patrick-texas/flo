# Back up and restore

**`flo backup` saves what people made. It does not save the flows.** It writes one file with:

- the settings database: sites, routers, ranges, labels, dashboards, alerts, accounts and the audit;
- the files of `/etc/flo`, with the passwords and the keys;
- the settings that the collector uses.

The file is small, a few MB. It holds secrets, so only root can read it. **Copy it to another server:** a backup on the disk that fails
is none.

It holds what a link in `/etc/flo` leads to, and the two keys of `worker.*_key_file` also when they are in another folder. It does not hold the
certificate of `network.ca_file` or the password of `network.proxy_password_file` when you keep them outside `/etc/flo`: `flo backup` says so, and you save them
yourself.

## Make one

<!-- test: backup -->
```sh
sudo flo backup
```

The file goes to `/var/backups/flo`. Name another folder after the command, such as one on a mounted share. It must be there: flo does not make it. The name of the file has the name of the
server in it, so several servers can use one share. flo keeps the newest 14 of this server there: `--keep 30` keeps 30.

**Each night, to a share:** make a folder on the share, such as `/mnt/backup/flo`, and name that one. When the share is not mounted, the folder is not there. `flo
backup` then fails, and does not fill the disk of this server. **`flo check health` and `flo doctor` warn an hour later,** until a backup works again.

Put this line in `/etc/cron.d/flo-backup`. Choose a time before the nightly updates of the databases. Those run at 03:00 of `time.zone`, and cron uses the time zone
of the server: `timedatectl` shows it.

```text
30 1 * * * root /usr/bin/flo backup /mnt/backup/flo
```

`flo self-update` makes its own copy before each update.

A backup or a restore that is killed leaves a hidden folder with the passwords and keys, such as `.making-...` or `.restore-...`. Only root can read it. The
next backup into the same folder removes it, when it is a day old.

## Put one back

```sh
ls /var/backups/flo
sudo flo restore /var/backups/flo/flo-SERVER-20260102T030405Z.tar.gz
```

**Restore only a file that you trust.** Its settings and its database come into force with the rights of root.

1. flo checks the file: that it is whole, unchanged, and not from a newer flo. When PostgreSQL has another port on this server, the settings get it.
2. It saves the state of now, for the way back, as `before-restore-....tar.gz`. The newest 5 of these stay.
3. It stops the web pages, the API and the worker. **The collector goes on, and no flow is lost.**
4. It raises the numbers of sites, ranges and all other things above those that stored flows have. So no new site ever takes the past of
   another one. This needs the flow database: when it does not answer, nothing is changed.
5. It puts the settings, the accounts and the keys back. A settings file in `conf.d` that the backup does not have goes out of force: it gets the ending `.old`.
   **Everybody must sign in again,** also on wall screens. A token that somebody ended after the backup stays ended. **Each account gets back the
   role and the password that it had then,** also a password that was changed because it had leaked. flo names each account that can sign in again,
   has a higher role than before the restore, or has an older password. The audit gets a line for the restore.
6. It publishes the settings again, starts what ran before, and gives the nightly updates the time zone of the backup.

The [demo network](../guide/start.md#try-it-with-the-demo) does not come back by a restore: when the pages show your own network now, they still do afterward.

When the backup has other addresses in `collector.listen`, flo opens them, and flows of one or two seconds are lost.

What people changed after the backup is lost. Flows stay. Flows that arrived in between keep the site and the category that they got then.
**A correction of stored flows that has begun goes on after the restore,** with the settings of the backup: the page Admin, Jobs shows it. One that has not begun is lost.

**When it fails half way,** the web pages, the API and the worker stand still, and the message names the file of step 2. `flo restore` takes it back, and starts them again.

## On a new server

[Install flo](install.md) up to the end of step 3, copy the backup there, and restore it:

<!-- test: new-server -->
```sh
sudo flo restore flo-backup.tar.gz
```

Then look at the whole server with `sudo flo doctor`.

The first admin of the new installation is gone then: sign in with an account of the backup. Give the service address to the new
server, and all routers send there. Until then `flo doctor` says that the server does not have the address.

## The flows

One day of flow records can take 100 GB and more, so `flo backup` leaves them out. When you need them on another disk, use the
backup of ClickHouse itself: [`BACKUP DATABASE flo`](https://clickhouse.com/docs/operations/backup). flo has not tested that. A second server that
receives the same flows comes in a later release.

A snapshot of a virtual machine is no backup: it lies on the same disk, and going back to it loses all flows since.
