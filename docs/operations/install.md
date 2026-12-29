# Installing flo

This guide takes a new Ubuntu 26.04 server to a flo that receives flows. It takes about 20 minutes. Do the steps in their
order.

## Before you start

| You need | Why |
|---|---|
| Ubuntu 26.04 on amd64, with `sudo` | flo is tested on it alone |
| A processor with AVX2 | ClickHouse needs it. In a virtual machine, choose the processor type of the host |
| 16 processor cores, 64 GB of memory and 2 TB of NVMe disk to begin | [Sizing](../design/architecture.md#sizing) says when that is too small |
| HTTPS to `apt.postgresql.org` and `packages.clickhouse.com` | flo gets both databases from their makers. [Without the Internet](#a-server-without-the-internet) there is another way |
| HTTPS to `github.com`, `api.github.com`, `raw.githubusercontent.com` and `release-assets.githubusercontent.com` | For the releases of flo: GitHub sends each download on to the last one. You can also [carry the files by hand](update.md#from-a-file) |
| UDP 2055 and 4739 open from your routers to the server | NetFlow v9 and IPFIX |

**Give flo a service address:** a second IPv4 and IPv6 address on the server, only for flows. All routers send to it. When
flo moves to another server later, the address moves along, and no router changes. Put it on the server so that it stays after a restart: on Ubuntu, one more
line under `addresses` in `/etc/netplan/`, and then `sudo netplan apply`. Name it in `collector.listen`. `flo doctor` says when the server does not have it.

## 1. Get the package

Each release on [GitHub](https://github.com/robert-patrick-texas/flo/releases) has the package, the list `SHA256SUMS`, and its
signature `SHA256SUMS.sig`. The signature covers the list, and the list covers the package. **`apt` checks neither, so do it here:**

```sh
version=1.2.3   # the release that you want
base=https://github.com/robert-patrick-texas/flo/releases/download/v$version
curl -fL -O "$base/flo_${version}_amd64.deb" -O "$base/SHA256SUMS" -O "$base/SHA256SUMS.sig"
curl -fLO "https://raw.githubusercontent.com/robert-patrick-texas/flo/v$version/packaging/release-signers"
grep -v '^#' release-signers | awk 'NF {print $3, $4}' | ssh-keygen -lf -   # the fingerprint of the key
ssh-keygen -Y verify -f release-signers -I flo-release -n flo-release -s SHA256SUMS.sig < SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
```

**Compare the fingerprint with the one in the [README](../../README.md#releases).** The last two commands must say `Good "flo-release" signature` and `OK`. If one
of the three is wrong, stop.

## 2. Install it

<!-- test: install -->
```sh
sudo apt-get update
sudo apt-get install -y ./flo_*_amd64.deb
```

Nothing starts yet. The programs are in `/opt/flo`, the settings in `/etc/flo`, and the data in `/var/lib/flo`.

## 3. Prepare the server

`flo setup` shows what it will do and asks once. Then it adds the two databases, makes the first admin, and starts flo. It
asks for a sign-in name and for a password of 15 or more characters.

**Not in the time zone of New York? Say so first.** Each day on the pages begins at midnight of `time.zone`, and the nightly updates of both databases run at
03:00 there. Run `sudo flo config edit`, and write:

```toml
[time]
zone = "Europe/Berlin"
```

<!-- test: setup -->
```sh
sudo flo setup
```

It may run again: it leaves out what is done.

**It changes these things on the server,** and nothing else:

| What | Where |
|---|---|
| Two package repositories with their keys, unless the server has them | `/etc/apt/sources.list.d/flo-*.sources`, `/etc/apt/keyrings/` |
| ClickHouse stays in the line 26.8 | `/etc/apt/preferences.d/flo-clickhouse` |
| Ubuntu installs the fixes of both databases each night at 03:00 | `/etc/apt/apt.conf.d/52flo-unattended-upgrades`, and a file for each timer of apt and for that of flo, in `/etc/systemd/system/*.timer.d/` |
| ClickHouse listens on this server only, and asks for a password | `/etc/clickhouse-server/config.d/flo.xml` and `users.d/flo.xml` |
| The kernel keeps up to 128 MB for each socket while flo restarts. A larger limit stays | `/etc/sysctl.d/60-flo.conf` |
| flo receives flows on the addresses of `collector.listen` | `/etc/systemd/system/flo-listen.socket.d/flo.conf` |
| Only with other folders in the options: flo may write there | `/etc/systemd/system/flo*.service.d/flo.conf` |
| Only with a proxy in the options: `apt` uses it | `/etc/apt/apt.conf.d/52flo-proxy` |

**Never edit `/etc/clickhouse-server/config.xml` or `users.xml`.** An edit stops all updates of ClickHouse, and nothing says so. Put
a file of your own in `config.d` or `users.d`.

## 4. Check it

<!-- test: check -->
```sh
sudo flo doctor
```

It names each thing that is wrong, and what to do. Run it again after each change of the server.

## 5. Say who may always sign in

After five wrong passwords in a row, each further try for that name waits. So somebody outside could keep your people out by
typing wrong passwords. **Put the networks of your operators in `auth.trusted_sources`, in IPv4 and IPv6:** tries from there
never wait.

```sh
sudo flo config edit
```

```toml
[auth]
trusted_sources = ["192.0.2.0/24", "2001:db8:42::/48"]
```

Never put the address of your web proxy there. When the proxy does not say who a person is, everybody looks like the
proxy, and then nobody ever waits. `flo doctor` finds this mistake.

flo saves the file only without a mistake, and offers to put it in force. [All options](configuration.md). Before `flo setup` has run, it only saves the file.

flo opens the editor of Ubuntu. For another one: `sudo EDITOR=vim flo config edit`. A small server may have none: `sudo apt-get install nano`.

**A folder on a disk of its own,** such as `spool.directory`: mount the disk first. flo makes a folder that is not there. One that is there must belong to
the service that writes in it, and `flo config edit` says to whom.

## 6. Put TLS before the web pages

flo answers on `127.0.0.1:8480` without TLS. nginx on the same server adds it:

<!-- test: nginx-install -->
```sh
sudo apt-get install -y nginx
```

Put your certificate in place, and your name for `flo.example.com` in the example. Then turn it on:

<!-- test: nginx -->
```sh
sudo cp /opt/flo/share/flo.conf /etc/nginx/sites-available/flo
sudo ln -s ../sites-available/flo /etc/nginx/sites-enabled/flo
sudo nginx -t
sudo systemctl reload nginx
```

**The proxy must replace `X-Forwarded-For`** and not add to it, as the example does. flo believes that header only from the
addresses in `api.trusted_proxies`. A proxy on another server needs its address there, and `api.listen` with an address that it
can reach. Then let only the proxy reach that port.

**Below a path of a site that you have,** such as `https://example.com/flo/`: take `/opt/flo/share/flo-path.conf` in place of the example. It says how.
Put flo there only beside applications that you trust as much as flo: each of them can read what the browser keeps for that site, and with it the
sign-in of flo.

## 7. Tell flo about the network

1. [Sites, address ranges and organizations](organizations.md)
2. [Routers](routers.md)

## Watch flo itself

`flo check health` is one line in the form of Nagios and CheckMK, and it ends with 0 (OK), 1 (WARNING), 2 (CRITICAL) or 3 (UNKNOWN).
It is about your own network, also while the pages show the demo. So are `flo doctor`, `flo status` and the figures for Prometheus.
Run it each minute, as root:

<!-- test: health -->
```sh
sudo flo check health
```

For an agent with a user of its own, allow this one command: put this line in a file with `sudo visudo -f /etc/sudoers.d/flo-health`.

```text
nagios ALL=(root) NOPASSWD: /usr/bin/flo check health
```

Prometheus reads `http://127.0.0.1:8480/api/v1/metrics`. From another server it needs a service token, or its address in
`api.metrics_from`.

## A server without the Internet

flo downloads nothing by itself: only `apt` does.

- **With a mirror.** Mirror the suite `resolute-pgdg` of `https://apt.postgresql.org/pub/repos/apt` and the suite `lts` of
  `https://packages.clickhouse.com/deb`, with their signed lists. Give the server your lines for them in `/etc/apt/sources.list.d` before `flo
  setup`. It then uses yours and adds none. The keys are in `/opt/flo/share/keys`. **Copy them to `/etc/apt/keyrings` first, and name the copies in your lines:** the folder
  `/opt/flo` goes when you remove flo, and then neither database gets a fix. Ubuntu knows a repository by the name in its signed list, so a mirror that signs
  a list of its own gets no nightly fixes: `flo doctor` says so.
- **With a folder.** The same files in a folder work too: `URIs: file:/srv/mirror/...`. Each patch of ClickHouse is about 250 MB.
- The server also needs its Ubuntu packages, from your mirror of Ubuntu.
- Carry each release of flo with `SHA256SUMS` and `SHA256SUMS.sig`. Check the first one as in step 1, and keep its three files: the first
  update needs them for the way back. From then on, [`flo self-update --file`](update.md#from-a-file) does it.

## A proxy, or a company certificate

- **Proxy:** put it in `network.https_proxy` with `flo config edit` before `flo setup`. flo and `apt` then use it. When the proxy asks
  for a password, put that in a file and name it in `network.proxy_password_file`. `apt` does not read that file: give `apt` its proxy yourself, in
  `/etc/apt/apt.conf.d`. `apt` goes to the hosts in `network.no_proxy` without the proxy, but only to names and addresses of IPv4: it knows no prefixes. After a change of
  these options, run `flo setup` again.
- **A certificate of the company,** where a firewall opens TLS: put it in the folder `/usr/local/share/ca-certificates` with the ending `.crt`, and run
  `sudo update-ca-certificates`. flo and `apt` both use it. `network.ca_file` is for a certificate that only flo should trust.

## In an Incus container

flo runs in a system container. Three things differ:

- **Raise the receive buffer on the host.** The container cannot: `sudo sysctl -w net.core.rmem_max=134217728`, and a file in `/etc/sysctl.d` there.
  `flo doctor` says when it is too small.
- **Give the container an address of its own,** on a bridge of the host. With address translation, all routers look like the host.
- **Update the host too.** It has the kernel, and `flo check health` cannot see that the host waits for a restart.

## Remove flo

<!-- test: remove -->
```sh
sudo apt-get remove -y flo
```

This keeps the settings, the flows and both databases: install flo again, and what ran runs again. `apt-get purge flo` also removes `/etc/flo`, with the
passwords and keys: [make a backup](backup.md) first. **Never purge `postgresql-19`:** that deletes its data without a question.
