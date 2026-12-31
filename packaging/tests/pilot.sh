#!/usr/bin/env bash
# The pilot as a whole (M2): install, set up, import the files of a made-up network, take an hour of its flows, and ask for the
# totals on the command line. run.sh then opens the pages of this server in a browser: web/e2e-server.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "install and set up"
check "the package installs" install_flo
check "flo setup prepares the server" setup_flo

section "the made-up network"
# Its hour ended some minutes ago. The collector takes its time from the flows, so an hour comes in a minute.
from=$(date -u -d '-65 minutes' +%Y-%m-%dT%H:%M:00Z) to=$(date -u -d '-5 minutes' +%Y-%m-%dT%H:%M:00Z)
sed "s/^from = 20.*/from = $from/" /scenarios/import.toml >/root/import.toml
/opt/flo/bin/flogen files /root/import.toml --loopback --out /root/flows >/dev/null
printf '\n[collector]\nlisten = ["127.0.0.1:2055"]\nclock = "traffic"\n' >>/etc/flo/config.toml
# What flod kept on disk has the time of now, and the hour is older.
check "the collector takes the time of the traffic" bash -c 'systemctl stop flod && find /var/lib/flo/collector -mindepth 1 -delete && flo setup --yes && systemctl restart flod'

check "each of its files goes in, and the collector knows it" import_network
install -m 0644 -t /srv /root/flows/as-data.csv
socket() { curl -sf --unix-socket /run/flo/api.sock -H 'Content-Type: application/json' "$@"; }
check "a source of AS data" socket -d '{"kind":"as-data","name":"AS data","address":"/srv/as-data.csv","every_minutes":1440,"enabled":true}' http://flo/api/v1/sources
check "flo-worker reads it" await 60 bash -c 'compgen -G "/var/lib/flo/published/as-data-*.csv"'
check "the collector has the newest settings" await 90 settings_in_force
# The roles in the files make flo-worker count the stored flows again. That job takes the first minute of a router for the one in which it
# was registered. Here that is the first minute of the hour, which is whole: so the job must end before the flows come.
jobs_done() { is "$(pg "SELECT count(*) FROM job WHERE kind = 'rebuild' AND state IN ('waiting', 'running')")" 0; }
check "nothing waits to be counted again" await 120 jobs_done
check "a rule about all traffic" socket -d '{"name":"All traffic","kind":"traffic","severity":"warning","enabled":true,"content":{"over":1}}' http://flo/api/v1/alert-rules

section "an hour of flows"
check "they are sent" /opt/flo/bin/flogen send /root/import.toml --loopback --to 127.0.0.1:2055 --out /root/flows
check "every flow is stored once" await 120 flows_all
note "flo must show $(flows_truth), and has $(flows_stored)"
# The clock of the traffic stands still now, so the last minute would stay open, and its coverage would not be known.
check "flod closes the last minute" bash -c 'flo spool drain --limit 2m && systemctl restart flod'

judged() { is "$(pg 'SELECT count(*) FROM alert_check')" 1; }
check "flo-worker judges the rule" await 90 judged

section "the same totals on the command line"
total() { flo top apps --from "$from" --to "$to" --measure "$1" -o json | python3 -Ic 'import json, sys; t = json.load(sys.stdin)["total"]; print(int(t["in"] + t["out"]))'; }
truth() { python3 -Ic 'import json, sys; print(json.load(open("/root/flows/truth.json"))["total"][sys.argv[1]])' "$1"; }
for measure in bytes packets flows; do check "$measure: $(truth $measure)" is "$(total $measure)" "$(truth $measure)"; done
# Each host has all of its own traffic, at both ends of a flow. So the first one is a server in a data center, and the planted host that sent the most is below it.
busy=$(python3 -Ic 'import json; h = json.load(open("/root/flows/truth.json"))["hosts"]; print(max(h, key=lambda k: h[k]["out"]["bytes"]))')
first=$(python3 -Ic 'import json; h = json.load(open("/root/flows/truth.json"))["hosts"]; print(max(h, key=lambda k: h[k]["in"]["bytes"] + h[k]["out"]["bytes"]))')
truth_of() { python3 -Ic 'import json, sys; h = json.load(open("/root/flows/truth.json"))["hosts"][sys.argv[1]]; print(h["in"]["bytes"], h["out"]["bytes"])' "$1"; }
row() { flo top "$1" --from "$from" --to "$to" --measure bytes -o json | python3 -Ic 'import json, sys; r = json.load(sys.stdin)["rows"][0]; print(r["key"][0]["name"], int(r["in"]), int(r["out"]))'; }
total_of() { flo top apps --search "$1" --from "$from" --to "$to" --measure bytes -o json | python3 -Ic 'import json, sys; t = json.load(sys.stdin)["total"]; print(int(t["in"]), int(t["out"]))'; }
check "the busiest host is $first, with the bytes of the truth file" is "$(row hosts)" "$first $(truth_of "$first")"
check "the host that sent the most, $busy, has those of the truth file" is "$(total_of "host:$busy")" "$(truth_of "$busy")"

section "a server by its name"
# flo-worker counts by server each minute, in a table of its own. After a change it counts the stored days again. A question for one server also reads
# the flow records. All of it must give the bytes of the truth file.
second=$(python3 -Ic 'import json, sys; h = json.load(open("/root/flows/truth.json"))["hosts"]; print(sorted((k for k in h if k != sys.argv[1]), key=lambda k: -h[k]["in"]["bytes"])[0])' "$first")
counted() { is "$(row servers)" "Payroll $(truth_of "$1")"; }
check "a person names it" flo servers add Payroll --address "$first"
check "flo top servers has its bytes" await 240 counted "$first"
check "a question for it has them too" is "$(total_of server:payroll)" "$(truth_of "$first")"
check "it moves to another address" flo servers change Payroll --add "$second" --remove "$first"
check "the stored hour follows" await 240 counted "$second"
check "in a question for it too" is "$(total_of server:payroll)" "$(truth_of "$second")"

section "a name for a host, and the removal of old flow records"
printf 'address,name\n203.0.113.250,Partner.example.com\n' >/root/hosts.csv
check "a file gives a name to a host outside" flo import hosts /root/hosts.csv --yes
named() { flo explain 203.0.113.250 | grep -q 'partner\.example\.com'; }
check "flo shows it" named
# A thousand records of three days ago. flo-api makes the job, and flo-worker removes them.
old() { ch -q "SELECT count() FROM flo.flow WHERE time < now() - INTERVAL 2 DAY"; }
ch -q "INSERT INTO flo.flow SELECT * REPLACE (time - INTERVAL 3 DAY AS time, start - INTERVAL 3 DAY AS start, end - INTERVAL 3 DAY AS end) FROM (SELECT * FROM flo.flow LIMIT 1000)"
check "there are flow records of three days ago" is "$(old)" 1000
check "flo flows remove takes them" flo flows remove --before "$(date -u -d '-1 day' +%Y-%m-%dT00:00:00Z)" --reason "Test" --yes
check "they are gone" is "$(old)" 0
check "and the hour is still whole" flows_all

# What the browser needs to know, and an account for each role.
for role in operator read-only; do
    name=${role/read-only/reader}
    check "an account with the role $role" flo user add "$name" --name "Example $name" --role $role
    id=$(pg "SELECT id FROM account WHERE sign_in = '$name'")
    check "with a password that the browser knows" socket -X PUT -d "{\"password\":\"$PASSWORD\",\"must_change\":false}" "http://flo/api/v1/accounts/$id/password"
done
printf '{"from": "%s", "to": "%s", "name": "jsmith", "password": "%s", "busy": "%s", "server": "%s"}\n' "$from" "$to" "$PASSWORD" "$busy" "$(pg "SELECT id FROM server WHERE name = 'Payroll'")" >/root/flows/pilot.json
finish
