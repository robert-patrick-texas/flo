#!/usr/bin/env bash
# What flo setup meets on a server that is not empty, and what people do wrong.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "a server that is not right"
install_flo >/dev/null 2>&1
cp /etc/flo/config.toml /root/config.toml
refused "config edit without an editor" env -u EDITOR flo config edit
check "it names one to install" grep -q 'sudo apt-get install nano' /root/refused.log
cat >/root/early <<'SH'
#!/bin/sh
printf '[log]\nlevel = "debug"\n' >"$1"
SH
chmod 755 /root/early
check "before flo setup, config edit saves and restarts nothing" bash -c 'EDITOR=/root/early flo config edit conf.d/50-early.toml </dev/null 2>&1 | tee /root/edit | grep "flo is not turned on yet" && ! grep -q "in force" /root/edit'
rm -f /etc/flo/conf.d/50-early.toml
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

section "a flow database that takes long to start, as after a crash"
systemctl stop flo.target clickhouse-server
mkdir -p /run/systemd/system/clickhouse-server.service.d
printf '[Service]\nExecStartPre=/bin/sleep 25\n' >/run/systemd/system/clickhouse-server.service.d/slow.conf
systemctl daemon-reload
systemctl start --no-block clickhouse-server flo.target
check "flod receives long before that" await 12 systemctl is-active flod
check "the flow database still starts" is "$(systemctl is-active clickhouse-server)" activating
rm -f /run/systemd/system/clickhouse-server.service.d/slow.conf
systemctl daemon-reload
check "then all of flo runs" await 60 systemctl is-active clickhouse-server flo-api flo-worker flod

section "a flod that fails again and again, while flows come"
shut_in() { systemctl show -p NoNewPrivileges,CapabilityBoundingSet,ProtectSystem,ProtectHome,PrivateDevices,RestrictAddressFamilies,MemoryDenyWriteExecute flod | sort | tr '\n' ' '; }
check "flod has no more rights than it needs" is "$(shut_in)" 'CapabilityBoundingSet= MemoryDenyWriteExecute=yes NoNewPrivileges=yes PrivateDevices=yes ProtectHome=yes ProtectSystem=strict RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX '
opened=$(systemctl show -p InvocationID --value flo-listen.socket)
mkdir -p /run/systemd/system/flod.service.d
printf '[Service]\nExecStart=\nExecStart=/bin/false\n' >/run/systemd/system/flod.service.d/fails.conf
systemctl daemon-reload
systemd-run --quiet --unit packets python3 -Ic 'import socket, time
s = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
while True: s.sendto(b"x", ("::1", 2055)); time.sleep(0.01)'
# systemd gives up after five starts in 10 seconds, where a unit does not say otherwise.
for _ in $(seq 12); do systemctl restart flod >/dev/null 2>&1 || true; done
check "the sockets stay open" is "$(systemctl show -p ActiveState,InvocationID --value flo-listen.socket | tr '\n' ' ')" "active $opened "
systemctl stop packets
rm -f /run/systemd/system/flod.service.d/fails.conf
systemctl daemon-reload
check "flod runs again by itself" await 20 systemctl is-active flod
for _ in $(seq 12); do systemctl restart flo-listen.socket || break; done
check "the sockets open however often a person tries" systemctl is-active flo-listen.socket
systemctl start flod

section "an address for flows that the server does not have"
printf '[collector]\nlisten = ["192.0.2.10:2055"]\n' >/etc/flo/conf.d/60-address.toml
check "config validate warns" bash -c 'flo config validate 2>&1 | grep "WARNING: collector.listen has 192.0.2.10:2055, and this server does not have the address"'
flo setup --yes >/root/setup.log 2>&1
flo doctor >/root/doctor 2>&1
check "doctor names it" grep -q '^fault.*does not have the address 192.0.2.10' /root/doctor
rm -f /etc/flo/conf.d/60-address.toml
flo setup --yes >/root/setup.log 2>&1
flo doctor >/root/doctor 2>&1
refused "and then no more" grep 'does not have the address' /root/doctor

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
first=$(cat /etc/flo/config.toml)
as_before() { printf '%s\n' "$first" >/etc/flo/config.toml; }
echo '["192.0.2.0"]' >/root/typed
refused "a mistake is not saved" bash -c 'echo n | flo config edit'
check "the file is as it was" is "$(sha256sum /etc/flo/config.toml)" "$before"
echo '["127.0.0.0/8"]' >/root/typed
check "a proxy among the trusted sources gives a warning" bash -c 'echo y | flo config edit 2>&1 | grep "WARNING: auth.trusted_sources holds 127.0.0.0/8"'
flo doctor >/root/doctor 2>&1
check "and a fault of doctor" grep -q '^fault.*auth.trusted_sources holds' /root/doctor
check "the services take it, so an update is not stopped" bash -c 'dpkg-reconfigure flo >/root/update.log 2>&1; ! grep -q "NOT FINISHED" /root/update.log && systemctl is-active flod flo-api flo-worker'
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

section "a no, and what comes after it"
# shellcheck disable=SC2016 # the editor expands it
type_this() { printf "#!/bin/sh\nprintf '%%b' '%s' >>\"\$1\"\n" "$1" >/root/editor; }
has_port() { grep -qi "^ *[0-9]*: [0-9A-F]*:$1 " /proc/net/udp6; }
sed -i 's/9995/9996/' /etc/flo/config.toml # as a person with another editor
type_this '\n# a note\n'
check "a no leaves the old addresses open, and says what to do" bash -c 'echo n | flo config edit 2>&1 | grep "not in force yet.*flo setup --yes"'
flo doctor >/root/doctor 2>&1
check "doctor says that the addresses differ" grep -q '^fault.*collector.listen says \[::\]:9996' /root/doctor
systemctl daemon-reload
systemctl restart flod
check "systemd keeps its sockets, also after a reload of the units" has_port 270B
type_this '\n[retention]\nflow_days = 11\n'
check "the next yes opens the new ones too" bash -c 'echo y | flo config edit 2>&1 | grep "in force"'
check "they are open" has_port 270C
refused "and the old ones are not" has_port 270B
type_this '\n[capture]\nmax_size = "2 GB"\n[spool]\ndirectory = "/srv/spool"\n'
check "an option that needs a restart, and a no" bash -c 'echo n | flo config edit 2>&1 | grep "not in force yet"'
type_this '\n[snmp]\ntimeout = "6s"\n'
check "the next yes restarts for it" bash -c 'echo y | flo config edit 2>&1 | tee /root/edit | grep "in force" && grep -q "A restart is needed for spool.directory" /root/edit'
check "flod runs with a spool on a disk of its own" bash -c 'systemctl is-active flod && [ -e /srv/spool/lock ]'
check "flo made the folder for it" is "$(stat -c %U:%a /srv/spool)" flo-collector:750
type_this '\n[log]\nlevel = "debug"\n'
check "then nothing waits any more" bash -c 'echo y | flo config edit 2>&1 | grep "Nothing stops"'
type_this '\n[time]\nzone = "Europe/Berlin"\n'
check "another time zone" bash -c 'echo y | flo config edit 2>&1 | grep "in force"'
check "the nightly updates follow it" bash -c 'systemctl cat apt-daily-upgrade.timer | grep -q "03:00 Europe/Berlin"'

section "a port that another program has"
systemd-run --quiet --unit taken9997 python3 -Ic 'import socket, time; s = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); s.bind(("::", 9997)); time.sleep(1e6)'
await 10 has_port 270D
type_this '\n'
sed -i 's/9996/9997/' /etc/flo/config.toml
refused "config edit says no" bash -c 'echo y | flo config edit'
check "it says why, and that flows arrive on the old address" bash -c 'grep -q "another program may have the port" /root/refused.log && grep -q "The addresses of before are open again" /root/refused.log'
check "flod receives there" bash -c 'systemctl is-active flo-listen.socket flod && grep -qi ":270C " /proc/net/udp6'
systemctl stop taken9997
check "flo setup opens the new one when the port is free" flo setup --yes
check "it is open" has_port 270D

section "settings that the services cannot read"
echo >/etc/flo/conf.d/70-x.toml; chmod 600 /etc/flo/conf.d/70-x.toml
refused "config validate finds it" flo config validate
check "it names the file" grep -q '70-x.toml' /root/refused.log
flo doctor >/root/doctor 2>&1
check "so does doctor" grep -q '^fault.*70-x.toml' /root/doctor
rm -f /etc/flo/conf.d/70-x.toml
as_before; chgrp flo /etc/flo/config.toml
flo setup --yes >/root/setup.log 2>&1 && systemctl restart flod flo-api flo-worker
check "the options of before are back" bash -c 'systemctl is-active flod && ! systemctl cat flod | grep -q /srv/spool && flo config validate'

section "Ctrl-C at a question"
cat >/root/ctrlc.py <<'PY'
import os, pty, sys, time
pid, fd = pty.fork()
if pid == 0:
    os.execvp(sys.argv[1], sys.argv[1:])
seen = b""
while not (b"[y/N]" in seen or b"Password for" in seen):
    seen += os.read(fd, 1000)
os.write(fd, b"\x03")
for _ in range(50):
    if os.waitpid(pid, os.WNOHANG)[0]:
        sys.exit(0)
    time.sleep(0.1)
sys.exit("it still runs")
PY
check "flo setup ends" python3 -I /root/ctrlc.py flo setup

section "another apt at work, and a nightly update that waits"
# As a server that ran its nightly update in the morning: with the time of flo, the timer has missed one and starts it at once.
apt-get purge -y -q clickhouse-client clickhouse-server >/dev/null 2>&1
rm -rf /etc/systemd/system/apt-daily-upgrade.timer.d /etc/systemd/system/apt-daily.timer.d
systemctl daemon-reload
touch -d '3 days ago' /var/lib/systemd/timers/stamp-apt-daily-upgrade.timer /var/lib/systemd/timers/stamp-apt-daily.timer
cat >/root/hold.py <<'PY'
import fcntl, time
locks = [open(p, "w") for p in ("/var/lib/apt/lists/lock", "/var/lib/dpkg/lock-frontend")]
for f in locks:
    fcntl.lockf(f, fcntl.LOCK_EX)
time.sleep(15)
PY
systemd-run --quiet --unit hold python3 -I /root/hold.py
sleep 1
check "setup waits for another apt" bash -c 'flo setup --yes 2>&1 | tee /root/setup.log | grep "waits for another apt" && grep -q "flo runs" /root/setup.log'
await 120 bash -c '! systemctl is-active -q apt-daily.service apt-daily-upgrade.service'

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
flo setup --yes >/root/setup.log 2>&1
flo doctor >/root/doctor 2>&1
refused "setup puts the list right" grep 'fixes of ClickHouse:' /root/doctor
finish
