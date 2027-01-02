#!/usr/bin/env bash
# PT-08: install, set up, check, receive flows, and remove, with the commands of the guide.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "install"
check "the package installs, and brings what it needs" install_flo
check "nothing runs yet" bash -c '! systemctl is-active flod flo-listen.socket flo-api flo-worker'
note "version: $(flo --version)"

section "set up"
check "flo setup prepares the server" setup_flo
grep -v '^ *$' /root/check.log | sed 's/^/      /'
[ "$failures" = 0 ] || finish
for unit in flo.target flo-listen.socket flod flo-api flo-worker clickhouse-server postgresql@19-main; do
    check "$unit runs" systemctl is-active "$unit"
done
check "flo starts with the server" systemctl is-enabled flo.target flod flo-api flo-worker flo-listen.socket
check "ClickHouse is of the line 26.8" grep -q '^26\.8\.' <<<"$(version clickhouse-server)"
check "the admin is there, with a password" is "$(pg "SELECT sign_in, name, role, password_hash LIKE '\$argon2id\$%' FROM account")" 'jsmith|Jo Smith|admin|t'
check "the password is in no journal" bash -c "! journalctl --no-pager | grep -q 'battery staple'"
check "a second run changes nothing" bash -c 'flo setup --yes 2>&1 | tee /root/second; ! grep -E "wrote|made|installs" /root/second'

section "who may read what"
may() { runuser -u "$1" -- cat "$2"; } # not "test -r": in Ubuntu 26.04 it looks at the first group of a user only
ask_flod() { runuser -u "$1" -- curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status; }
check "flod reads the password of the one who writes" may flo-collector /etc/flo/clickhouse.password
refused "flo-api does not" may flo-api /etc/flo/clickhouse.password
check "flo-api reads the password of the one who reads" may flo-api /etc/flo/clickhouse-read.password
check "flo-worker reads the key that opens secrets" may flo-worker /etc/flo/worker.key
refused "flo-api does not" may flo-api /etc/flo/worker.key
refused "flod does not" may flo-collector /etc/flo/worker.key
check "flo-api seals with the public key" may flo-api /etc/flo/worker.pub
refused "nobody else reads the settings" may nobody /etc/flo/config.toml
check "flo-worker may ask the collector" ask_flod flo-worker
refused "flo-api may not: it could stop it" ask_flod flo-api
refused "flod has no access to the settings database" runuser -u flo-collector -- psql -h /var/run/postgresql -d flo -c 'SELECT 1'
reader() { CLICKHOUSE_USER=flo_read CLICKHOUSE_PASSWORD=$(cat /etc/flo/clickhouse-read.password) clickhouse-client --host 127.0.0.1 -q "$1"; }
check "the reader reads flows, with limits of its own" reader 'SELECT count() FROM flo.flow SETTINGS max_execution_time = 5'
refused "the reader writes nothing" reader 'TRUNCATE TABLE flo.flow'
refused "the reader reads nothing else" reader 'SELECT count() FROM system.query_log'
check "the reader sees the parts of its own tables alone" is "$(reader "SELECT countIf(database = 'flo') > 0, countIf(NOT startsWith(database, 'flo')) FROM system.parts")" $'1\t0'
refused "the reader opens no address" reader "SELECT * FROM url('http://127.0.0.1/', LineAsString)"
refused "the user default is gone" env CLICKHOUSE_USER=default clickhouse-client --host 127.0.0.1 -q 'SELECT 1'
ports() { awk 'FNR > 1 && $4 == "0A" {print $2}' /proc/net/tcp /proc/net/tcp6; }
refused "of ClickHouse only the native port is open" grep -E ':(1FBB|238C|238D|2391)$' <<<"$(ports)"
check "and only on this server" is "$(ports | grep ':2328$')" 0100007F:2328

section "flows"
flows_files 2 2000
check "a network goes in from its files" import_network
flows_send
await 20 bash -c 'systemctl is-active -q flows'
sleep 1; check "they arrive" systemctl is-active flows
note "a restart of flod while flows arrive"
sleep 20; check "flod restarts" systemctl restart flod
check "every flow is stored once: $(flows_truth)" flows_end 200
note "stored: $(flows_stored)"
check "the kernel dropped none" is "$(ch -q 'SELECT sum(kernel_drops) FROM flo.collector_1m')" 0

section "check"
guide install check | tee /root/doctor; code=${PIPESTATUS[0]}
note "flo doctor ended with $code"
check "doctor finds no fault but the parts that are not built" bash -c "! grep -E '^ *fault' /root/doctor | grep -v 'flo-api'"
guide install health; code=$?
note "flo check health ended with $code"
if [ -S /run/flo/api.sock ]; then
    check "doctor finds no fault" test "$(grep -c '^fault' /root/doctor)" = 0
    check "health is no CRITICAL" test "$code" -lt 2
else
    note "flo-api of this build answers nothing yet"
fi

section "nginx, with TLS"
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj '/CN=flo.example.com' -keyout /etc/ssl/private/flo.example.com.key -out /etc/ssl/certs/flo.example.com.pem 2>/dev/null
check "nginx installs" guide install nginx-install
systemctl stop test-mirror # it has the ports 80 and 443 in this container
rm -f /etc/nginx/sites-enabled/default
systemctl restart nginx
check "the example is right" guide install nginx
answer() { curl -sk --resolve flo.example.com:443:127.0.0.1 -o /dev/null -D - https://flo.example.com/; }
# A reload returns before nginx answers by the new settings.
check "it answers with TLS, and asks for TLS from now on" await 10 bash -c "$(declare -f answer); answer | grep -qi '^strict-transport-security: max-age='"
rm -f /etc/nginx/sites-enabled/flo
systemctl stop nginx
systemctl start test-mirror

section "remove"
rows=$(ch -q 'SELECT count() FROM flo.flow')
check "there are flows" test "$rows" -gt 0
check "the package goes" guide install remove
check "flo is gone" bash -c '! systemctl is-active flod flo-listen.socket flo-api flo-worker && [ ! -e /usr/bin/flo ]'
check "the settings stay" test -s /etc/flo/config.toml -a -s /etc/flo/worker.key
check "the flows stay" is "$(ch -q 'SELECT count() FROM flo.flow')" "$rows"
check "the accounts stay" is "$(pg 'SELECT count(*) FROM account')" 1
check "it installs again" install_flo
check "what ran runs again, without flo setup" systemctl is-active flo-listen.socket flod flo-api flo-worker flo.target
check "setup asks for no admin" bash -c 'echo y | flo setup'
check "flod runs again" systemctl is-active flod
check "a purge leaves the flows" bash -c 'apt-get purge -y -q flo && [ ! -e /etc/flo ] && [ ! -e /etc/systemd/system/flo-listen.socket.d ] && [ ! -e /etc/systemd/system/flo-update.timer.d ] && [ -d /var/lib/flo/spool ]'
check "the databases stay" is "$(pg 'SELECT count(*) FROM account')" 1
finish
