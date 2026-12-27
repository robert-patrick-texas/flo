#!/usr/bin/env bash
# What flo setup meets on a server that is not empty, and what people do wrong.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "a server that is not right"
install_flo >/dev/null 2>&1
cp /etc/flo/config.toml /root/config.toml
systemd-run --quiet --unit taken9000 python3 -Ic 'import socket, time; s = socket.create_server(("127.0.0.1", 9000)); time.sleep(1e6)'
systemd-run --quiet --unit taken5432 python3 -Ic 'import socket, time; s = socket.create_server(("127.0.0.1", 5432)); time.sleep(1e6)'
await 10 bash -c 'exec 3<>/dev/tcp/127.0.0.1/9000'
refused "setup stops when port 9000 is taken" flo setup --yes --admin jsmith
check "it says so, and what to do" grep -q 'another program listens on 127.0.0.1:9000' /root/refused.log
check "it changed nothing" bash -c '[ ! -e /etc/apt/preferences.d/flo-clickhouse ] && [ ! -e /etc/flo/worker.key ]'
printf '\n[clickhouse]\naddress = "127.0.0.1:9100"\n' >>/etc/flo/config.toml
# The site has PostgreSQL's repository already, with a key file of its own.
install -D -m 0644 /srv/keys/postgresql.asc /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
printf 'Types: deb\nURIs: https://apt.postgresql.org/pub/repos/apt\nSuites: resolute-pgdg\nComponents: main\nSigned-By: /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc\n' >/etc/apt/sources.list.d/pgdg.sources

section "a password that is too short, and then the right one"
echo short >/root/short
refused "setup refuses it" env CLICKHOUSE_USER=flo flo setup --yes --admin jsmith --name 'Jo Smith' --password-file /root/short
check "it says why" grep -qi '15' /root/refused.log
echo "$PASSWORD" >/root/password
# CLICKHOUSE_USER in the shell of a person once gave the files of ClickHouse to that user.
check "a second try goes on where the first one stopped" env CLICKHOUSE_USER=flo CLICKHOUSE_PASSWORD=x flo setup --yes --admin jsmith --name 'Jo Smith' --password-file /root/password
check "one admin is there" is "$(pg "SELECT count(*), min(role) FROM account")" '1|admin'
check "the files of ClickHouse are its own" is "$(stat -c %U /var/lib/clickhouse /etc/clickhouse-server/config.d/flo.xml | sort -u)" clickhouse
check "the repository of the site is used, and no second line for it" bash -c '[ ! -e /etc/apt/sources.list.d/flo-postgresql.sources ] && apt-get -qq --error-on=any update'
CH_PORT=9100
check "ClickHouse listens on the other port" is "$(ch -q 'SELECT 1')" 1
check "PostgreSQL has another port, and flo knows it" bash -c 'pg_lsclusters -h | grep -q " 5433 " && grep -q "port=5433" /etc/flo/config.toml'
check "flod runs" systemctl is-active flod
await 30 bash -c 'flo spool status | grep -q "No flow waits"'
note "$(flo spool status | tail -2 | tr '\n' ' ')"

section "mistakes in the settings"
refused "config validate finds a wrong value" bash -c 'printf "[spool]\nmax_size = \"lots\"\n" >/etc/flo/conf.d/50-site.toml; flo config validate'
check "it names the file and the line" grep -q '/etc/flo/conf.d/50-site.toml:2: spool.max_size' /root/refused.log
flo doctor >/root/doctor 2>&1
check "doctor finds it" grep -q '^fault.*would not start again' /root/doctor
flo check health >/root/health; code=$?
check "check health is CRITICAL, in one line" bash -c "[ $code = 2 ] && [ \$(wc -l </root/health) = 1 ] && grep -q '^FLO CRITICAL - settings' /root/health"
rm -f /etc/flo/conf.d/50-site.toml

section "flo config edit"
cat >/root/editor <<'SH'
#!/bin/sh
printf '\n[auth]\ntrusted_sources = %s\n' "$(cat /root/typed)" >>"$1"
SH
chmod 755 /root/editor
export EDITOR=/root/editor
before=$(sha256sum /etc/flo/config.toml)
echo '["192.0.2.0"]' >/root/typed
refused "a mistake is not saved" bash -c 'echo n | flo config edit'
check "the file is as it was" is "$(sha256sum /etc/flo/config.toml)" "$before"
echo '["127.0.0.0/8"]' >/root/typed
check "a proxy among the trusted sources gives a warning" bash -c 'echo y | flo config edit 2>&1 | grep "WARNING: auth.trusted_sources holds 127.0.0.0/8"'
flo doctor >/root/doctor 2>&1
check "and a fault of doctor" grep -q '^fault.*auth.trusted_sources holds' /root/doctor
cp /etc/flo/config.toml.old /etc/flo/config.toml; chgrp flo /etc/flo/config.toml
echo '["192.0.2.0/24", "2001:db8:42::/48"]' >/root/typed
pid=$(systemctl show -p MainPID --value flod)
check "a right change is saved" bash -c 'echo y | flo config edit 2>&1 | grep "in force"'
check "only its options are told: flod is the same process" is "$(systemctl show -p MainPID --value flod)" "$pid"
check "it shows" bash -c 'flo config show-effective trusted_sources | grep -q "192.0.2.0/24, 2001:db8:42::/48"'
# shellcheck disable=SC2016 # the editor expands it
printf '#!/bin/sh\nprintf "\\n[collector]\\nlisten = [\\"[::]:9995\\"]\\n" >>"$1"\n' >/root/editor
check "another port for flows" bash -c 'echo y | flo config edit 2>&1 | grep "in force"'
check "the socket is open there" bash -c 'grep -qi ":270B " /proc/net/udp6 && ! grep -qi ":0807 " /proc/net/udp6'
check "flod uses it" bash -c 'flo doctor | grep -E "came in the last|No packet|less than a minute" | grep -v 2055'

section "what stops the updates of ClickHouse without a word"
sed -i 's/<level>trace<\/level>/<level>information<\/level>/' /etc/clickhouse-server/config.xml
apt-mark hold clickhouse-client >/dev/null
flo doctor >/root/doctor 2>&1
check "doctor finds an edit of config.xml" grep -q '^fault.*edited /etc/clickhouse-server/config.xml' /root/doctor
check "doctor finds a package that is held" grep -q '^warning.*clickhouse-client is held' /root/doctor
chmod o+r /etc/flo/worker.key
rm -f /etc/apt/apt.conf.d/52flo-unattended-upgrades
flo doctor >/root/doctor 2>&1
check "doctor finds a key that everybody can read" grep -q '^fault.*can read /etc/flo/worker.key' /root/doctor
check "doctor finds a list without ClickHouse" grep -q '^fault.*fixes of ClickHouse' /root/doctor
check "setup puts the list right" bash -c 'flo setup --yes && flo doctor | grep -vq "fixes of ClickHouse:"'
finish
