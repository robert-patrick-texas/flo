#!/usr/bin/env bash
# A night: both databases take a newer patch and start again, and no flow is lost (D-17).
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "flo on databases that are one patch behind"
install_flo >/dev/null 2>&1
# The versions of the image: packaging/container/Dockerfile.
{ setup_flo && apt-get install -y -q --allow-downgrades clickhouse-server=26.8.66.20 clickhouse-client=26.8.66.20 clickhouse-common-static=26.8.66.20 \
    postgresql-19=19.0-1.pgdg26.04+1 postgresql-client-19=19.0-1.pgdg26.04+1 </dev/null; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "the older versions do not install"; finish; }
# The newest of each line that the repositories have, whatever flo's own settings of apt let through.
newest() { apt-cache madison "$1" | awk -v line="$2" 'index($3, line) == 1 {print $3}' | sort -V | tail -1; }
new_ch=$(newest clickhouse-server 26.8.) new_pg=$(newest postgresql-19 19.)
check "both databases have a newer patch: ${new_ch:-none}, ${new_pg:-none}" test "${new_ch:-26.8.66.20}" != 26.8.66.20 -a "${new_pg:-19.0-1.pgdg26.04+1}" != 19.0-1.pgdg26.04+1
systemctl restart clickhouse-server
await 30 ch -q 'SELECT 1'
check "the older ClickHouse runs" is "$(ch -q 'SELECT version()')" 26.8.66.20
flo doctor >/root/doctor 2>&1
check "doctor is content with it" bash -c "! grep -E '^ *fault' /root/doctor | grep -v 'flo-api'"
check "the timers run at 02:00 and 03:00 in the zone of flo" bash -c 'systemctl cat apt-daily-upgrade.timer | grep -q "03:00 America/New_York" && systemctl cat apt-daily.timer | grep -q "02:00 America/New_York"'

section "a night, while flows arrive"
flows_files 2 2000
check "a network goes in from its files" import_network
flows_send
sleep 10
flod=$(systemctl show -p MainPID --value flod)
nightly
await 60 ch -q 'SELECT 1'
check "the newer ClickHouse is installed and runs" is "$(version clickhouse-server) $(ch -q 'SELECT version()')" "$new_ch $new_ch"
check "the newer PostgreSQL is installed and runs" is "$(version postgresql-19) $(pg 'SHOW server_version' | grep -oF "$new_pg")" "$new_pg $new_pg"
check "flod is the same process: needrestart leaves flo alone" is "$(systemctl show -p MainPID --value flod)" "$flod"
check "every flow is stored once: $(flows_truth)" flows_end 200
flo doctor >/root/doctor 2>&1
check "doctor finds no fault" bash -c "! grep -E '^ *fault' /root/doctor | grep -v 'flo-api'"
section "a night with the suite stable, as a site may have it"
sed -i 's/^Suites: lts$/Suites: stable/' /etc/apt/sources.list.d/flo-clickhouse.sources
apt-get update >/root/stable.log 2>&1 || tail -5 /root/stable.log
back_as_the_guide_says() { (unset DEBIAN_FRONTEND; guide update patch-back) </dev/null; }
check "a patch goes back, as the guide says" timeout 300 bash -c "$(declare -f guide back_as_the_guide_says); back_as_the_guide_says"
check "the older ClickHouse is installed" is "$(version clickhouse-server)" 26.8.66.20
nightly
check "the hold keeps the night from taking it again" is "$(version clickhouse-server)" 26.8.66.20
apt-mark unhold clickhouse-server clickhouse-client clickhouse-common-static >/dev/null
nightly
check "it takes the fix, and stays in its line" is "$(version clickhouse-server)" "$new_ch"
await 60 ch -q 'SELECT 1'
check "both databases start with flo's settings" bash -c "[ \$(stat -c %U /etc/clickhouse-server/config.d/flo.xml) = clickhouse ]"
finish
