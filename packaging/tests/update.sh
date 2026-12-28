#!/usr/bin/env bash
# "apt install" of a later release while flows arrive. flo self-update does the same, with a check and a way back.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

{ install_flo && setup_flo; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "flo does not install"; finish; }
running() { curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["version"])'; }

section "a later release, while flows arrive"
flows_begin 2 2000
sleep 15
# The made-up network is not in the settings database. So flod keeps it in its own copy, and the published file is again
# what the database says: else the update would publish the database over it.
rm -f /var/lib/flo/published/settings.json
echo '{}' | runuser -u flo-worker -- flo setup database >/dev/null
systemctl stop flo-worker # a person stopped it
# The flo setup of an older release gave fewer rights in ClickHouse.
users=/etc/clickhouse-server/users.d/flo.xml
sed -i '/system.detached_parts/d' $users
lacks() { ! ch -q 'SHOW GRANTS' | grep detached_parts; }
await 20 lacks
flo doctor >/root/doctor 2>&1
check "doctor names the right that is missing, and what to do" bash -c "grep -q '^warning.*SELECT ON system.detached_parts' /root/doctor && grep -q 'about flow database: sudo flo setup --yes' /root/doctor"
socket=$(systemctl show -p ActiveEnterTimestampMonotonic --value flo-listen.socket)
cp /dist/flo-later.deb /root/flo_later_amd64.deb
check "apt installs it" bash -c "cd /root && apt-get install -y -q ./flo_later_amd64.deb </dev/null"
await 20 running
check "flod runs the later release" is "$(running)" 99.0.0
refused "the update has given that right" lacks
check "before flod started" test "$(stat -c %Y $users)" -le "$(date -d "$(systemctl show -p ExecMainStartTimestamp --value flod)" +%s)"
check "flo-api was restarted" systemctl is-active flo-api
check "what a person stopped stays stopped" bash -c '! systemctl is-active flo-worker'
check "the sockets were never closed" is "$(systemctl show -p ActiveEnterTimestampMonotonic --value flo-listen.socket)" "$socket"
systemctl start flo-worker

section "a mistake in the settings, and an update"
printf '[spool]\nmax_size = "lots"\n' >/etc/flo/conf.d/50-site.toml
pid=$(systemctl show -p MainPID --value flod)
check "apt ends well: a broken package would stop all other updates" bash -c "cd /root && cp /dist/flo.deb flo_first_amd64.deb && apt-get install -y -q --allow-downgrades ./flo_first_amd64.deb </dev/null >/root/update.log 2>&1"
check "it says that it is not finished, and why" bash -c "grep -q 'NOT FINISHED' /root/update.log && grep -q '50-site.toml:2: spool.max_size' /root/update.log"
check "flod runs on" is "$(systemctl show -p MainPID --value flod)" "$pid"
rm -f /etc/flo/conf.d/50-site.toml
lost=$(pg "DELETE FROM migration WHERE number = 20 RETURNING name") # its file cannot run a second time
check "a change of the tables that fails is said too" bash -c 'dpkg-reconfigure flo >/root/update.log 2>&1; grep -q "NOT FINISHED" /root/update.log && grep -q "0020_settings.sql" /root/update.log'
check "flod runs on" is "$(systemctl show -p MainPID --value flod)" "$pid"
pg "INSERT INTO migration (number, name) VALUES (20, '$lost')"
check "dpkg-reconfigure finishes it" bash -c '! dpkg-reconfigure flo 2>&1 | grep "NOT FINISHED"'
await 20 running
check "flod runs what is installed" is "$(running)" "$(version flo)"
check "every flow is stored once: $(flows_truth)" flows_end 200

section "an older release over a newer one"
pg "INSERT INTO migration (number, name) VALUES (9999, '9999_later.sql')"
flo doctor >/root/doctor 2>&1
check "doctor does not send a person to flo setup" bash -c "grep -q '^fault.*older than its settings database' /root/doctor && grep -q 'about settings database: Put back the backup' /root/doctor"
refused "flo setup says the same" flo setup --yes
check "in the same words" grep -q 'Put back the backup from before the newer release' /root/refused.log
finish
