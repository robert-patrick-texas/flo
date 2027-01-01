# Options

<!-- Made by make config-docs from internal/config/options.toml. Change that file, not this one. -->

flo reads `/etc/flo/config.toml`, then each file in `/etc/flo/conf.d/` in the order of their names. A later file wins.
An option that is in no file has its default. `flo config edit` opens the file and checks it before it saves, and
`flo config show-effective` shows what is in force and where each value comes from.

A size is a number with B, KB, MB, GB or TB. A duration is a number with s, m, h or d.

## [node]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `name` | `""` | text | Name of this server on the pages. Empty: its host name. *Needs a restart.* |
| `collector` | `1` | 1 to 65535 | Number of this collector. It stands in every flow record. Two servers never share one, and it never changes. *Needs a restart.* |
| `role` | `"primary"` | primary, backup | Role of this server. With one server it is primary. backup is for a later release. *Needs a restart.* |

## [time]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `zone` | `"America/New_York"` | a time zone | The time zone of every page, for everybody, such as Europe/Berlin. A day begins at its midnight. Storage, the API and exported files use UTC. *Needs a restart.* |

## [settings]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `directory` | `"/var/lib/flo/published"` | a path | Where flo-api and flo-worker publish the settings for the collector, as settings.json. The collector looks for a newer one every 2 seconds. *Needs a restart.* |

## [collector]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `listen` | `["[::]:2055", "[::]:4739"]` | address:port | Where flows arrive (UDP), for IPv4 and IPv6. systemd holds these sockets, so a change needs flo-listen.socket too: flo config edit does both. Give the service address here when the server has one. *Needs a restart.* |
| `receive_buffer` | `"128 MB"` | 1 MB to 1 GB | What the kernel may hold for each socket while nobody reads it. 128 MB covered a gap of 22 seconds at 100,000 records a second in a test. net.core.rmem_max must allow it: flo doctor checks. *Needs a restart.* |
| `directory` | `"/var/lib/flo/collector"` | a path | Where the collector keeps templates and the last good settings, so that it starts without the databases. *Needs a restart.* |
| `waiting_senders` | `1000` | 10 to 100000 | How many senders that are not registered flo remembers, with their templates. More are dropped and counted, so false senders cannot fill the memory. |
| `template_wait` | `"90s"` | 0s to 10m | How long a packet waits for its template before its records are given up and counted. |
| `clock` | `"system"` | system, traffic | traffic takes the newest export time as now, so that a test sends a made-up day in minutes. It needs exactly one address in collector.listen, and a test that begins again at an older time needs an empty collector.directory. Never on a real server: flo doctor reports it as a fault. *Needs a restart.* |

## [spool]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `directory` | `"/var/lib/flo/spool"` | a path | Where flows wait for the database. Best on a disk of its own. *Needs a restart.* |
| `max_size` | `"100 GB"` | 100 MB to 100 TB | Most disk space for waiting flows. When it is full, new flows are given up and counted. 100,000 records a second need about 30 GB an hour. Stored batches stay for a day, in a quarter of it at most. They go first when flows need the space, or when less than a twentieth of the disk is free. |
| `batch_records` | `250000` | 1000 to 1000000 | Most records in one batch to the database. |
| `batch_time` | `"3s"` | 1s to 60s | A batch goes after this time, also when it is not full. Longer means fewer, larger writes and later pages. |

## [capture]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `directory` | `"/var/lib/flo/capture"` | a path | Where flo capture writes. A capture holds real addresses: treat it like the flows. *Needs a restart.* |
| `max_size` | `"1 GB"` | 1 MB to 100 GB | A capture stops at this size. |

## [clickhouse]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `address` | `"127.0.0.1:9000"` | address:port | The flow database, at its native port. *Needs a restart.* |
| `database` | `"flo"` | text | Name of the database that holds the flows. *Needs a restart.* |
| `demo_database` | `"flo_demo"` | text | Name of the database that flo demo fills. Real flows never go there. *Needs a restart.* |
| `user` | `"flo"` | text | User of the flow database for flod and flo-worker, who write to it. *Needs a restart.* |
| `password_file` | `"/etc/flo/clickhouse.password"` | a path | A file that holds only the password. flo setup makes it, for flod and flo-worker to read. Empty: no password. *Needs a restart.* |
| `read_user` | `"flo_read"` | text | User of the flow database for flo-api. It can read and change nothing. flo setup makes it. *Needs a restart.* |
| `read_password_file` | `"/etc/flo/clickhouse-read.password"` | a path | A file that holds only the password of clickhouse.read_user. flo setup makes it. Empty: no password. *Needs a restart.* |

## [postgres]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `connection` | `"host=/var/run/postgresql dbname=flo options='-c role=flo'"` |  | The settings database, as a connection string. A password here is refused: use the socket, or a .pgpass file. Without a user, each service signs in as its own: flo-api and flo-worker are members of the role flo, which owns the tables, and flod has no access. *Needs a restart.* |

## [retention]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `flow_days` | `10` | 1 to 90 | Days that each flow record is kept. 10, 15 and 30 are the planned choices. Single hosts, ports and tags reach back only this far. This and the other options of days need flows that come in: when the two days before today have none, flo removes no old data, because the clock of the server may be wrong. |
| `minute_days` | `30` | 1 to 400 | Days that the summaries by 1 and 5 minutes are kept: sites, interfaces, ranges, providers and hosts. |
| `hour_days` | `400` | 1 to 3660 | Days that the summaries by hour are kept, for sites, interfaces and providers. |
| `range_hour_days` | `90` | 1 to 3660 | Days that the summary of range pairs by hour is kept. It is the largest one. Filters by group, label and organization reach back this far. |
| `pair_days` | `30` | 0 to 400 | Days that Host pairs are kept: who talked to whom, by the hour. They name people's computers. 0 turns them off and removes them. |
| `pair_percent` | `10` | 1 to 50 | The most that Host pairs take of the disk of the flow database, in percent. When they take more, their oldest day goes, but never one of the newest 2 days. When flo must remove data early for another limit, the days of Host pairs without flow records go first. |
| `health_days` | `400` | 7 to 3660 | Days that coverage, interface counters and the measures of routers are kept. Keep it as long as the longest summary: without coverage a page cannot say how complete a total is. |
| `audit_days` | `730` | 30 to 3660 | Days that the audit, the log of searches, the list of imports and closed alerts are kept. An admin can clear the first two earlier: flo audit clear. |
| `disk_percent` | `70` | 30 to 95 | When the disk of the flow database is fuller than this, flo removes the oldest day of flow records early, one every ten minutes, and says so. When only the newest day is left, the oldest part of the largest summary goes. It removes nothing when what it may remove takes less than a tenth of the used space: then other files fill the disk. The strictest one of disk_percent, disk_free and max_size counts. |
| `disk_free` | `"0 B"` | 0 B to 1000 TB | This much of the disk of the flow database stays free, such as 100 GB. When less is free, flo removes data early, as for disk_percent. 0 B: no such limit. |
| `max_size` | `"0 B"` | 0 B to 1000 TB | The most that the flow records and summaries of flo take on the disk, with those of the demo network. When they take more, flo removes data early, as for disk_percent. Coverage and other measures are small and do not count. 0 B: no such limit. |

## [query]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `timeout` | `"20s"` | 1s to 10m | A question that takes longer is stopped, and the page says what to make smaller. |
| `memory` | `"4 GB"` | 100 MB to 1 TB | Most memory of the database for one question. |
| `read_records` | `5000000000` | 1000000 to 1000000000000 | Most flow records and summary rows that one question may read. More is refused before it starts, and the page says what to make smaller. |
| `at_once` | `16` | 1 to 200 | Questions that run at the same time. The others wait in line. The collector goes first in any case. *Needs a restart.* |
| `at_once_per_account` | `6` | 1 to 50 | Of these, most for one person or token. The others wait in line, up to query.timeout. When 50 of one person wait, flo refuses more. |
| `cores` | `0` | 0 to 512 | Most processor cores for one question. 0: half of the server. |
| `export_rows` | `10000000` | 1000 to 1000000000 | An export stops at this many rows, and the file says so. |
| `export_size` | `"2 GB"` | 1 MB to 1 TB | An export stops at this size. |
| `export_total` | `"20 GB"` | 10 MB to 10 TB | Most disk space for the files of all exports. When it is used up, flo refuses a new export and says when the next file goes. Each file goes after a day. |
| `export_directory` | `"/var/lib/flo/export"` | a path | Where flo-api writes the files of exports. Its user needs the right to write there. They hold real addresses. *Needs a restart.* |

## [api]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `listen` | `"127.0.0.1:8480"` | address:port | Where the web pages and the API answer, without TLS. Put nginx or another proxy with TLS before it. *Needs a restart.* |
| `address` | `""` | http:// or https:// | The address at which people open flo, such as https://flo.example.com. A message about an alert has a link with it. Empty: no link. *Needs a restart.* |
| `socket` | `"/run/flo/api.sock"` | a path | The API for commands on this server. root is an admin there. *Needs a restart.* |
| `trusted_proxies` | `["127.0.0.1/32", "::1/128"]` | a prefix | Proxies whose X-Forwarded-For, X-Forwarded-Proto and X-Forwarded-Prefix flo believes. *Needs a restart.* |
| `metrics_from` | `["127.0.0.1/32", "::1/128"]` | a prefix | Who may read /api/v1/metrics without a token. |

## [auth]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `idle_timeout` | `"30m"` | 5m to 24h | A session ends after this time without use. What an open page asks by itself while nobody touches it is no use. |
| `lifetime` | `"12h"` | 10m to 7d | A session ends after this time in any case. |
| `password_length` | `15` | 8 to 128 | Fewest characters of a new password. |
| `wait_after` | `5` | 1 to 100 | After this many failed sign-ins in a row for one name, from all addresses together, each try for it waits: 1 second, then twice as long each time, up to auth.longest_wait. The right password ends the count. After ten times as many from one address over all names, that address waits too. |
| `longest_wait` | `"30s"` | 1s to 5m | Longest wait between two failed sign-ins. |
| `trusted_sources` | `[]` | a prefix | Networks that may always try to sign in, in IPv4 and IPv6, such as 192.0.2.0/24 and 2001:db8:42::/48. Their failed tries count, but they never wait. So nobody outside can keep your people out by failing on purpose. Never name a proxy here: everybody behind it would be trusted. |

## [worker]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `secret_key_file` | `"/etc/flo/worker.key"` | a path | The private key that opens the stored secrets of SNMP, of other systems and of the webhook. Only flo-worker can read it. flo setup makes it. Back it up: without it they must be typed again. *Needs a restart.* |
| `public_key_file` | `"/etc/flo/worker.pub"` | a path | The public key of that pair. flo-api seals a new secret with it, and cannot open one. *Needs a restart.* |
| `stop_percent` | `5` | 1 to 100 | An import that would remove more than this share of what a source supplies waits for an admin. |
| `reverse_dns` | `false` | bool | Look up the names of enterprise addresses, in the background. One host is one question to one name server, with one second for the answer. flo never asks about an outside address: its owner could see that. |
| `dns_servers` | `[]` | address:port | Name servers for that, such as 192.0.2.53:53. flo asks them in turn. Empty: the first one of this server. |
| `names_kept` | `"7d"` | 1h to 90d | How long a looked-up name is good. Then flo asks again, when the host has traffic. Where there was no name, it asks again after a day, or sooner when this is shorter. |

## [snmp]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `discover_at` | `"02:00"` | HH:MM | When flo asks the routers for their interfaces each day, in time.zone. It spreads them over 30 minutes. |
| `counters_every` | `"5m"` | 1m to 15m | How often flo reads the counters of interfaces that have a circuit. |
| `timeout` | `"5s"` | 1s to 60s | How long flo waits for an answer. It asks twice more. |

## [network]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `https_proxy` | `""` | http:// or https:// | Proxy for what leaves the server: updates, provider lists, webhooks. It may hold a user, as in http://flo@proxy.example.com:3128, and never a password. Empty: none. *Needs a restart.* |
| `proxy_password_file` | `""` | a path | A file that holds only the password for the proxy. Empty: none. *Needs a restart.* |
| `no_proxy` | `[]` | list | Names, addresses and prefixes that flo reaches without the proxy. *Needs a restart.* |
| `ca_file` | `""` | a path | A company certificate to trust beside those of the system. *Needs a restart.* |

## [update]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `repository` | `"robert-patrick-texas/flo"` | text | GitHub repository that flo self-update reads. |
| `channel` | `"stable"` | stable, prerelease | prerelease takes release candidates too, such as 1.2.3-rc.1. stable leaves them out. |
| `hold_version` | `""` | a version | Never go past this version. Empty: no hold. |
| `settle` | `"30s"` | 0s to 10m | How long an update waits before it checks the health of the new version. |

## [log]

| Option | Default | Allowed | Meaning |
|---|---|---|---|
| `level` | `"info"` | debug, info, warn, error | How much the services write to the journal. No level writes a secret. |
