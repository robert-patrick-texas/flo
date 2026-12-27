#!/usr/bin/env bash
# PT-08 and R-27: a backup brings back the settings and the accounts, on the same server and on a new one. What is added
# after a restore gets numbers that no stored flow has. Flows go on all the time.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

{ install_flo && setup_flo; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "flo does not install"; finish; }
version_of() { python3 -Ic 'import json, sys; print(json.load(open(sys.argv[1]))["version"])' "$1"; }
add_site() { as_flo "INSERT INTO site (code, name) VALUES ('$1', 'A site') RETURNING id"; }

section "a state worth keeping"
add_site S90 >/dev/null
as_flo "INSERT INTO session (token_hash, account_id, expires_at) SELECT 'cookie', min(id), now() + interval '1 hour' FROM account;
    INSERT INTO token (kind, name, role, token_hash, expires_at) VALUES ('service', 'script', 'admin', 'script', now() + interval '1 day')"
secret=$(sha256sum </etc/flo/worker.key)
save_as_the_guide_says() { guide backup backup | grep -o "/var/backups/flo/flo-.*gz" >/root/file; }
check "flo backup saves it" save_as_the_guide_says
file=$(cat /root/file)
check "only root reads it" is "$(stat -c '%a %U' "$file" /var/backups/flo | tr '\n' ' ')" '600 root 700 root '
check "it holds what it should" bash -c "tar -tzf $file | sort | tr '\n' ' ' | grep 'config/clickhouse-read.password config/clickhouse.password config/config.toml config/worker.key config/worker.pub manifest.json published/settings.json settings.dump'"
check "it holds no flows" bash -c "[ \$(stat -c %s $file) -lt 2000000 ]"

section "a nightly backup to a share that is not mounted"
refused "it fails" flo backup /mnt/backup/flo
touch -d '2 hours ago' /var/lib/flo/backup.failed
flo check health >/root/health
check "flo check health says so" grep -q 'last backup: The flo backup of .* failed: there is no folder /mnt/backup/flo' /root/health
check "the next one works" flo backup
flo check health >/root/health
refused "and nothing is said any more" grep 'last backup' /root/health

section "then people change things, and flows come with new numbers"
as_flo "SELECT setval(pg_get_serial_sequence('site', 'id'), 150)" >/dev/null
late=$(add_site S91)
flows_begin 2 500
sleep 45
as_flo "UPDATE account SET name = 'Somebody else'; DELETE FROM session; UPDATE token SET deleted_at = now()" >/dev/null
highest=$(ch -q 'SELECT greatest(max(src_site), max(dst_site)) FROM flo.flow')
note "the late site has the number $late, and stored flows have numbers up to $highest"
published=$(version_of /var/lib/flo/published/settings.json)
pid=$(systemctl show -p MainPID --value flod)

section "restore on the same server, while flows arrive"
check "flo restore puts it back" bash -c "echo y | flo restore $file 2>&1 | tee /root/restore"
grep -v '^ *wrote' /root/restore | sed 's/^/      /'
check "the site of the backup is there, and the late one is not" is "$(as_flo "SELECT string_agg(code, ' ') FROM site WHERE deleted_at IS NULL")" S90
check "the account is back, with its password" is "$(pg "SELECT name, role, password_hash LIKE '\$argon2id\$%' FROM account")" 'Jo Smith|admin|t'
check "nobody is signed in again, and the token stays ended" is "$(pg "SELECT (SELECT count(*) FROM session), (SELECT count(*) FROM token WHERE deleted_at IS NULL)")" '0|0'
check "the audit ends with the restore" is "$(pg "SELECT actor, name FROM audit ORDER BY id DESC LIMIT 1")" 'root|back to an older copy'
check "a new site has a number that no flow has" test "$(add_site S92)" -gt "$highest"
check "the settings have a higher version than those before" test "$(version_of /var/lib/flo/published/settings.json)" -gt "$published"
await 20 bash -c "flo spool status"
check "flod takes them" await 20 bash -c "[ \"\$(curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)[\"settings\"])')\" -gt $published ]"
check "flod, flo-api and flo-worker run" systemctl is-active flod flo-api flo-worker
note "flod was process $pid, and is $(systemctl show -p MainPID --value flod)"
check "the owner of the tables is flo, also of the extension" is "$(pg "SELECT string_agg(DISTINCT pg_get_userbyid(relowner), ',') FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind = 'r'")|$(pg "SELECT pg_get_userbyid(extowner) FROM pg_extension WHERE extname = 'btree_gist'")" 'flo|flo'
check "no copy of the database stays" is "$(DB=postgres pg "SELECT string_agg(datname, ' ' ORDER BY datname) FROM pg_database WHERE datname LIKE 'flo%'")" flo
before=$(find /var/backups/flo -name 'before-restore-*')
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

section "a backup of a server that differs: another port of PostgreSQL, other addresses for flows, fewer settings files"
mkdir /root/o && tar -xzf "$file" -C /root/o
cat >/root/repack.py <<'PY'
# Packs a folder again as a backup, with the right checksums: repack.py FOLDER FILE
import hashlib, io, json, os, sys, tarfile
folder, out = sys.argv[1:]
m = json.load(open(folder + "/manifest.json"))
names = [os.path.relpath(os.path.join(d, f), folder) for d, _, fs in os.walk(folder) for f in fs if f != "manifest.json"]
if os.environ.get("EVIL"):
    names.append("config/../cron.d/evil")
data = {n: b"* * * * * root true\n" if n.endswith("evil") else open(folder + "/" + n, "rb").read() for n in names}
m["files"] = {n: hashlib.sha256(d).hexdigest() for n, d in data.items()}
with tarfile.open(out, "w:gz") as t:
    for n, d in [("manifest.json", json.dumps(m).encode()), *data.items()]:
        i = tarfile.TarInfo(n)
        i.size = len(d)
        t.addfile(i, io.BytesIO(d))
PY
EVIL=1 python3 -I /root/repack.py /root/o /root/evil.tar.gz
refused "a file that would leave the folder" flo restore --yes /root/evil.tar.gz
check "it wrote nothing there" bash -c '[ ! -e /etc/cron.d/evil ] && grep -q "do not trust" /root/refused.log'
printf '\n[postgres]\nconnection = "host=/var/run/postgresql port=5433 dbname=flo options='"'-c role=flo'"'"\n[collector]\nlisten = ["[::]:9995"]\n' >>/root/o/config/config.toml
python3 -I /root/repack.py /root/o /root/other.tar.gz
printf '[retention]\nflow_days = 3\n' >/etc/flo/conf.d/90-later.toml
sequence=$(as_flo "SELECT setval(pg_get_serial_sequence('site', 'id'), 170)")
gone=$(add_site S93)
ch -q "INSERT INTO flo.site_pair_1h (time, src_site, bytes, flows) VALUES (toStartOfHour(now()), $gone, 1, 1)"
note "the site S93 has the number $gone after $sequence, and a stored row"
systemctl stop clickhouse-server
refused "without the flow database nobody knows the numbers, so nothing changes" flo restore --yes /root/other.tar.gz
check "it says so, and flo runs on" bash -c 'grep -q "nothing was changed" /root/refused.log && systemctl is-active flod flo-api flo-worker && [ -e /etc/flo/conf.d/90-later.toml ]'
systemctl start clickhouse-server; await 60 ch -q 'SELECT 1'
systemd-run --quiet --unit taken9995 python3 -Ic 'import socket, time; s = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); s.bind(("::", 9995)); time.sleep(1e6)'
sleep 1
refused "the addresses for flows are taken" flo restore --yes /root/other.tar.gz
check "all the rest is back and runs" bash -c 'grep -q "The addresses of before are open again" /root/refused.log && systemctl is-active flod flo-listen.socket flo-api flo-worker'
systemctl stop taken9995
check "flo restore puts it back" flo restore --yes /root/other.tar.gz
check "the port is that of this server" bash -c 'flo config show-effective postgres.connection | grep -q port=5432'
check "a settings file from after the backup is out of force" bash -c '[ -e /etc/flo/conf.d/90-later.toml.old ] && flo config show-effective flow_days | grep -q " 10 "'
systemctl stop flod.service 2>/dev/null
check "systemd holds the sockets of the backup, also while flod is stopped" grep -i ':270B ' /proc/net/udp6
systemctl start flod
check "a new site does not take the past of S93" test "$(add_site S94)" -gt "$gone"
check "flo runs" systemctl is-active flod flo-api flo-worker

section "the way back"
systemctl stop flo-api flo-worker; printf 'flo-api.service\nflo-worker.service' >/run/flo-restore-stopped # as a restore that failed
check "the state before is taken back" flo restore --yes "$file"
check "what the failed one stopped runs again" systemctl is-active flod flo-api flo-worker
check "the usual addresses are open again" bash -c 'grep -qi ":0807 " /proc/net/udp6 && ! grep -qi ":270B " /proc/net/udp6'
for _ in 1 2 3; do flo restore --yes "$file" >/dev/null 2>&1; done
check "five states before a restore stay" test "$(find /var/backups/flo -name 'before-restore-*' | wc -l)" = 5
add_site S92 >/dev/null

section "what a backup takes along"
install -D -m 0640 -g flo-worker /etc/flo/worker.key /etc/keys-of-flo/worker.key
printf '[worker]\nsecret_key_file = "/etc/keys-of-flo/worker.key"\n' >/srv/site.toml
ln -s /srv/site.toml /etc/flo/conf.d/50-site.toml
refused "a folder that is not there, as of a share that is not mounted" flo backup /root/share
mkdir /root/share
(flo backup /root/share & flo backup /root/share & flo backup /root/share & wait) >/root/three 2>&1
check "three at once are three files" test "$(find /root/share -name 'flo-*.tar.gz' | wc -l)" = 3
one=$(find /root/share -name 'flo-*.tar.gz' | head -1)
check "a file behind a link is in it, and a key in another folder" bash -c "tar -tzf $one | grep -x config/conf.d/50-site.toml && tar -tzf $one | grep -x keys/worker.secret_key_file"
rm -f /etc/flo/conf.d/50-site.toml /etc/keys-of-flo/worker.key
check "both come back" bash -c "flo restore --yes $one && [ -s /etc/keys-of-flo/worker.key ] && [ \"\$(stat -c %U:%G:%a /etc/keys-of-flo/worker.key)\" = root:flo-worker:640 ] && [ -s /etc/flo/conf.d/50-site.toml ]"
rm -f /etc/flo/conf.d/50-site.toml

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
