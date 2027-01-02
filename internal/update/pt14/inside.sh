# The part of PT-14 inside the container: run.sh starts it.
# shellcheck shell=bash disable=SC1091,SC2154 # lib.sh, with its count of failures, is packaging/tests/lib.sh
source /test/lib.sh

connection="host=/var/run/postgresql dbname=flo options='-c role=flo'"
# As flo-api would do it. change VERSION site|routers VALUE
change() { runuser -u flo-worker -- "/pt14/change-$1" "$connection" /var/lib/flo/published "$2" "$3"; }
# The notes are the last file of a release that run.sh writes.
release() {
    for _ in $(seq 1200); do [ -e "/pt14/github/v$1/notes.md" ] || [ -e /pt14/build.failed ] && break; sleep 0.5; done
    cp -r "/pt14/github/v$1" "/srv/github/v$1"
    [ -e "/pt14/github/v$1/notes.md" ] || { fail "$1 was not built"; finish; }
}
installed() { is "$(flo --version | cut -d' ' -f2)" "$1"; }
format_of() { python3 -Ic 'import json, sys; print(json.load(open(sys.argv[1]))["format"])' "$1"; }
published() { python3 -Ic 'import json; print(json.load(open("/var/lib/flo/published/settings.json"))["version"])'; }
kept() { python3 -Ic 'import json; print(json.load(open("/var/lib/flo/collector/settings.json"))["version"])'; }
# flod uses the published settings: its own copy has the same version.
in_force() { [ -n "$(kept)" ] && is "$(kept)" "$(published)"; }
socket_run() { systemctl show -p InvocationID --value flo-listen.socket; }
running() { for unit in flo-listen.socket flod flo-api flo-worker; do systemctl is-active "$unit" || return 1; done; }
flows() { ch -q 'SELECT count() FROM flo.flow'; }
more_flows() { [ "$(flows)" -gt "$1" ]; }
state() { python3 -Ic 'import json, sys; print(json.load(open("/var/lib/flo/update/state.json"))[sys.argv[1]])' "$1"; }
rights() { ch -q 'SHOW GRANTS' | grep -c detached_parts; }
reader_rights() { CLICKHOUSE_USER=flo_read CLICKHOUSE_PASSWORD=$(cat /etc/flo/clickhouse-read.password) clickhouse-client --host 127.0.0.1 -q 'SHOW GRANTS' | grep -c 'system\.parts'; }
update() { flo self-update "$@" >/root/update.log 2>&1; local code=$?; sed 's/^/      /' /root/update.log; return $code; }

section "GitHub, and flo 90.1.0"
mkdir -p /srv/github
echo '127.0.0.2 api.github.com' >>/etc/hosts
systemd-run --quiet --unit github python3 -I /pt14/github.py
release 90.1.0
check "flo installs" install_flo /pt14/github/v90.1.0/flo_90.1.0_amd64.deb
check "flo setup prepares the server" setup_flo
[ "$failures" = 0 ] || finish
cp /pt14/tls/ca.pem /etc/flo/test-ca.pem
printf '[update]\nsettle = "8s"\n[network]\nca_file = "/etc/flo/test-ca.pem"\n' >/etc/flo/conf.d/test.toml
chown root:flo /etc/flo/test-ca.pem /etc/flo/conf.d/test.toml && chmod 0640 /etc/flo/conf.d/test.toml
socket=$(socket_run)
cat >/root/flows.toml <<'TOML'
about = "Flows during an update"
seed = 7
from = 2026-12-14T10:00:00Z
minutes = 6

[network]
centers = 2
gateways = 1
sites = 10

[traffic]
records_per_second = 1000
ipv6 = 0.25
TOML
/opt/flo/bin/flogen files /root/flows.toml --now --loopback --out /root/flows >/dev/null
chmod -R a+rX /root/flows && chmod a+x /root
check "the routers are registered" change 90.1.0 routers /root/flows/settings.json
check "its flo setup did not give the right that a later release needs" is "$(rights)" 0
check "nor the one of the reader" is "$(reader_rights)" 0
first=$(change 90.1.0 site S01)
check "flod takes them" await 20 in_force
systemd-run --quiet --unit flows -p Type=exec -p StandardOutput=file:/root/flows.log -p StandardError=file:/root/flows.log \
    /opt/flo/bin/flogen send /root/flows.toml --now --loopback --out /root/flows
check "flows are stored" await 60 more_flows 1000
check "there is nothing newer" update --check
check "it says so" grep -q up-to-date /root/update.log

section "from 90.1.0 to 90.2.0"
release 90.2.0
check "--check finds it" update --check
check "it is available" grep -q '^available *90.1.0 *90.2.0' /root/update.log
# The new release changes this file of the package too. The edit stays, and dpkg asks nobody.
echo '# an edit by hand' >>/etc/needrestart/conf.d/flo.conf
edited() { [ "$(tail -1 /etc/needrestart/conf.d/flo.conf)" = '# an edit by hand' ]; }
before=$(flows)
update --yes; code=$?
check "the update ends well" is "$code" 0
check "flo is 90.2.0" installed 90.2.0
check "every service runs" running
check "the record says so" is "$(state result) $(state unfinished)" "updated False"
check "the edited file of the package stays" edited
check "flows are stored right after it" await 30 more_flows "$before"
check "the settings from before are there" is "$(pg "SELECT code FROM site WHERE id = $first")" S01
check "the new tables are there" pg 'SELECT count(*) FROM later'
check "the update gave the user of ClickHouse that right" is "$(rights)" 1
check "and the reader the other one" is "$(reader_rights)" 1
second=$(change 90.2.0 site S02)
check "the settings file has the higher format" is "$(format_of /var/lib/flo/published/settings.json)" 2
check "flod takes it" await 20 in_force
newest=$(published)

section "back to 90.1.0 by hand, while the flow database is away"
systemctl stop clickhouse-server
sleep 10
# The number of the format stands after the 8 letters of the head. flod seals the open file at its next start.
spool_of_2() { python3 -Ic 'import pathlib; assert any(p.read_bytes()[8:10] == b"\2\0" for p in pathlib.Path("/var/lib/flo/spool").glob("*.open"))'; }
check "flows in the higher format wait in the spool" spool_of_2
printf '[log]\nlevel = "info"\n' >/etc/flo/conf.d/mine.toml
flo self-update --rollback </dev/null >/root/ask.log 2>&1
check "it asks, and names what goes" grep -q 'created site.*S02' /root/ask.log
check "also the file that a person wrote" grep -q 'conf.d/mine.toml goes' /root/ask.log
echo 'not TOML' >/etc/flo/conf.d/mine.toml # and no mistake in it keeps flo from going back
check "without an answer nothing changes" installed 90.2.0
update --rollback --yes; code=$?
check "the way back ends well" is "$code" 0
check "flo is 90.1.0" installed 90.1.0
check "every service runs" running
check "the list of what went is kept" bash -c 'cat /var/lib/flo/update/backups/pre-update-*/lost.txt | grep -q "created site.*S02"'
check "the timer leaves 90.2.0 alone" is "$(state failed)" "['90.2.0']"
check "the settings file has the lower format" is "$(format_of /var/lib/flo/published/settings.json) $(format_of /var/lib/flo/collector/settings.json)" "1 1"
check "S02 is gone" is "$(pg "SELECT count(*) FROM site WHERE code = 'S02'")" 0
check "the new table is gone" is "$(pg "SELECT to_regclass('later') IS NULL")" t
third=$(change 90.1.0 site S03)
check "a new site gets a new number: $third, after $second" test "$third" -gt "$second"
check "the settings get a new version: $(published), after $newest" test "$(published)" -gt "$newest"
check "flod takes them" await 20 in_force
note "$(find /var/lib/flo/spool -name '*.batch' | wc -l) batches in the spool"
systemctl start clickhouse-server
check "ClickHouse is back" await 60 ch -q 'SELECT 1'
stored=$(flows)
check "flod stores what the newer one left" await 60 more_flows "$stored"

section "90.3.0 fails, and flo goes back by itself"
release 90.3.0
update --yes; code=$?
check "the update says that it failed" is "$code" 1
check "and why" grep -q 'flo-worker.service' /root/update.log
check "flo is 90.1.0" installed 90.1.0
check "every service runs" running
check "the record says so" is "$(state result) $(state failed)" "failed ['90.2.0', '90.3.0']"
check "S03 is there" is "$(pg "SELECT code FROM site WHERE id = $third")" S03
fourth=$(change 90.1.0 site S04)
check "a new site gets a new number: $fourth, after $third" test "$fourth" -gt "$third"
check "flod takes it" await 20 in_force
check "the timer's service runs" systemctl start flo-update.service
check "it leaves 90.3.0 alone" bash -c 'journalctl -u flo-update.service --no-pager -o cat | grep -q "90.3.0 failed before"'
check "flo is 90.1.0 still" installed 90.1.0

section "the power goes while dpkg works"
systemd-run --quiet --unit cut flo self-update --yes --version 90.2.0
for _ in $(seq 6000); do pgrep -f 'dpkg .*--configure' >/dev/null && break; sleep 0.01; done
systemctl kill -s KILL cut
note "dpkg says: $(dpkg --audit | head -1)"
# On a slow disk the killed dpkg still has its lock when flo goes back. So here it is always taken for a while.
python3 -Ic 'import fcntl, time; f = open("/var/lib/dpkg/lock", "a"); fcntl.lockf(f, fcntl.LOCK_EX); time.sleep(15)' &
refused "no other update begins" update --yes --version 90.2.0
check "and it says what to do" grep -q 'flo self-update --rollback' /root/update.log
update --rollback --yes; code=$?
check "the way back waits for the lock of dpkg" grep -q 'Waiting for it' /root/update.log
check "the way back ends well" is "$code" 0
check "flo is 90.1.0" installed 90.1.0
check "dpkg has no open work" is "$(dpkg --audit)" ''
check "every service runs" running
check "S04 is there" is "$(pg "SELECT code FROM site WHERE id = $fourth")" S04

section "90.2.0 again, from files"
systemctl stop github
cp /pt14/github/v90.2.0/flo_90.2.0_amd64.deb /pt14/github/v90.2.0/SHA256SUMS /pt14/github/v90.2.0/SHA256SUMS.sig /root/
echo x >>/root/SHA256SUMS
refused "a changed list is refused" update --yes --file /root/flo_90.2.0_amd64.deb --sums /root/SHA256SUMS --sig /root/SHA256SUMS.sig
check "flo is 90.1.0 still" installed 90.1.0
cp /pt14/github/v90.2.0/SHA256SUMS /root/
update --yes --file /root/flo_90.2.0_amd64.deb --sums /root/SHA256SUMS --sig /root/SHA256SUMS.sig
check "flo is 90.2.0" installed 90.2.0
check "every service runs" running

section "the flows"
check "the socket was open all the time" is "$(socket_run)" "$socket"
# The traffic went on over every step. Some seconds of it after the last one are enough.
before=$(flows)
check "flows are stored after the last update" await 30 more_flows "$before"
sleep 5
systemctl stop flows
sent=$(sed -n 's/.*: \([0-9]*\) records in .*/\1/p' /root/flows.log)
all_stored() { is "$(flows)" "$sent"; }
check "all $sent flows are stored, each one once" await 90 all_stored
note "stored: $(flows)"
check "the kernel dropped none" is "$(ch -q 'SELECT sum(kernel_drops) FROM flo.collector_1m')" 0
check "only root reads the backups" bash -c '! runuser -u flo-api -- ls /var/lib/flo/update'
finish
