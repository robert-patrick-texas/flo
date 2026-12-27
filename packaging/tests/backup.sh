#!/usr/bin/env bash
# PT-08 and R-27: a backup brings back the settings and the accounts, on the same server and on a new one. What is added
# after a restore gets numbers that no stored flow has. Flows go on all the time.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

{ install_flo && setup_flo; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "flo does not install"; finish; }
publish() { echo '{}' | runuser -u flo-worker -- flo setup database >/dev/null; } # as flo-worker does each minute
version_of() { python3 -Ic 'import json, sys; print(json.load(open(sys.argv[1]))["version"])' "$1"; }
add_site() { as_flo "INSERT INTO site (code, name) VALUES ('$1', 'A site') RETURNING id"; }
republish() { rm -f /var/lib/flo/published/settings.json && publish; }

section "a state worth keeping"
add_site S90 >/dev/null
secret=$(sha256sum </etc/flo/worker.key)
save_as_the_guide_says() { guide backup backup | grep -o "/var/backups/flo/flo-.*gz" >/root/file; }
check "flo backup saves it" save_as_the_guide_says
file=$(cat /root/file)
check "only root reads it" is "$(stat -c '%a %U' "$file" /var/backups/flo | tr '\n' ' ')" '600 root 700 root '
check "it holds what it should" bash -c "tar -tzf $file | sort | tr '\n' ' ' | grep 'config/clickhouse-read.password config/clickhouse.password config/config.toml config/worker.key config/worker.pub manifest.json published/settings.json settings.dump'"
check "it holds no flows" bash -c "[ \$(stat -c %s $file) -lt 2000000 ]"

section "then people change things, and flows come with new numbers"
as_flo "SELECT setval(pg_get_serial_sequence('site', 'id'), 150)" >/dev/null
late=$(add_site S91)
flows_begin 2 500
sleep 45
as_flo "UPDATE account SET name = 'Somebody else'" >/dev/null
highest=$(ch -q 'SELECT greatest(max(src_site), max(dst_site)) FROM flo.flow')
note "the late site has the number $late, and stored flows have numbers up to $highest"
published=$(version_of /var/lib/flo/published/settings.json)
pid=$(systemctl show -p MainPID --value flod)

section "restore on the same server, while flows arrive"
check "flo restore puts it back" bash -c "echo y | flo restore $file 2>&1 | tee /root/restore"
grep -v '^ *wrote' /root/restore | sed 's/^/      /'
check "the site of the backup is there, and the late one is not" is "$(as_flo "SELECT string_agg(code, ' ') FROM site WHERE deleted_at IS NULL")" S90
check "the account is back, with its password" is "$(pg "SELECT name, role, password_hash LIKE '\$argon2id\$%' FROM account")" 'Jo Smith|admin|t'
check "a new site has a number that no flow has" test "$(add_site S92)" -gt "$highest"
check "the settings have a higher version than those before" test "$(version_of /var/lib/flo/published/settings.json)" -gt "$published"
await 20 bash -c "flo spool status"
check "flod takes them" await 20 bash -c "[ \"\$(curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)[\"settings\"])')\" -gt $published ]"
check "flod, flo-api and flo-worker run" systemctl is-active flod flo-api flo-worker
note "flod was process $pid, and is $(systemctl show -p MainPID --value flod)"
check "the owner of the tables is flo, also of the extension" is "$(pg "SELECT string_agg(DISTINCT pg_get_userbyid(relowner), ',') FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind = 'r'")|$(pg "SELECT pg_get_userbyid(extowner) FROM pg_extension WHERE extname = 'btree_gist'")" 'flo|flo'
check "no copy of the database stays" is "$(DB=postgres pg "SELECT string_agg(datname, ' ' ORDER BY datname) FROM pg_database WHERE datname LIKE 'flo%'")" flo
before=$(ls /var/backups/flo/before-restore-*)
check "the state before was saved" test -s "$before"

section "a spool that is read again counts nothing twice"
await 150 bash -c '! systemctl is-active -q flows'
await 30 bash -c 'flo spool status | grep -q "No flow waits"'
stored=$(ch -q 'SELECT count(), sum(bytes) FROM flo.flow')
check "there are flows" test "$(ch -q 'SELECT count() FROM flo.flow')" -gt 1000
check "flo spool replay sends them again" flo spool replay --last 1m
sleep 2
await 60 bash -c 'flo spool status | grep -q "No flow waits"'
check "the totals are the same" is "$(ch -q 'SELECT count(), sum(bytes) FROM flo.flow')" "$stored"

section "files that are no backup of this flo"
head -c 5000 "$file" >/root/short.tar.gz
refused "a file that was cut short" flo restore --yes /root/short.tar.gz
again() { (cd /root/t && find config published settings.dump -type f | tar -czf "$1" manifest.json -T -); }
mkdir /root/t && tar -xzf "$file" -C /root/t && echo 'x = 1' >>/root/t/config/config.toml && again /root/changed.tar.gz
refused "a file that somebody changed" flo restore --yes /root/changed.tar.gz
check "it says so" grep -q 'checksum' /root/refused.log
sed -i 's/"version": "[^"]*"/"version": "98.0.0"/' /root/t/manifest.json && tar -xzf "$file" -C /root/t config/config.toml && again /root/newer.tar.gz
refused "a backup of a newer flo" flo restore --yes /root/newer.tar.gz
check "it says so" grep -q 'Update first' /root/refused.log
check "nothing changed: the site is there" is "$(as_flo "SELECT count(*) FROM site WHERE code = 'S92'")" 1
check "flo runs on" systemctl is-active flod flo-api flo-worker

section "a new server"
cp "$file" /root/kept.tar.gz
apt-get purge -y -q flo >/dev/null 2>&1
pg_dropcluster --stop 19 main && pg_createcluster --start 19 main >/dev/null
ch -q 'DROP DATABASE flo SYNC' 2>/dev/null || CLICKHOUSE_USER=x true
systemctl stop clickhouse-server
rm -rf /var/lib/flo /var/backups/flo /etc/clickhouse-server/config.d/flo.xml /etc/clickhouse-server/users.d/flo.xml
{ install_flo && setup_flo; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "flo does not install again"; }
check "the keys are new" test "$(sha256sum </etc/flo/worker.key)" != "$secret"
cp /root/kept.tar.gz /root/flo-backup.tar.gz
restore_as_the_guide_says() { echo y | guide backup new-server; }
check "flo restore, as the guide says" restore_as_the_guide_says
check "the key that opens stored secrets is back" is "$(sha256sum </etc/flo/worker.key)" "$secret"
check "the site is back" is "$(as_flo "SELECT string_agg(code, ' ') FROM site WHERE deleted_at IS NULL")" S90
check "both users of the flow database can sign in" bash -c 'flo doctor | grep "^ok *flow database"'
check "flo runs" systemctl is-active flod flo-api flo-worker
flo doctor >/root/doctor 2>&1
check "doctor finds no fault but the parts that are not built" bash -c "! grep -E '^ *fault' /root/doctor | grep -v 'flo-api'"
finish
