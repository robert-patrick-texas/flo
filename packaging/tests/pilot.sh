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
sent=/root/flows
/opt/flo/bin/flogen files /root/import.toml --loopback --out $sent >/dev/null
printf '\n[collector]\nlisten = ["127.0.0.1:2055"]\nclock = "traffic"\n' >>/etc/flo/config.toml
# What flod kept on disk has the time of now, and the hour is older.
check "the collector takes the time of the traffic" bash -c 'systemctl stop flod && find /var/lib/flo/collector -mindepth 1 -delete && flo setup --yes && systemctl restart flod'

bring() { flo import "$1" "$sent/$1.csv" --yes; }
for kind in sites organizations routers; do check "flo import $kind" bring $kind; done
# As if the routers were registered a day ago: a router has its interfaces since then, and not only from now on.
pg "UPDATE router SET created_at = created_at - interval '1 day'"
for kind in interfaces circuits ranges labels published-servers; do check "flo import $kind" bring $kind; done
install -m 0644 -t /srv $sent/as-data.csv
socket() { curl -sf --unix-socket /run/flo/api.sock -H 'Content-Type: application/json' "$@"; }
check "a source of AS data" socket -d '{"kind":"as-data","name":"AS data","address":"/srv/as-data.csv","every_minutes":1440,"enabled":true}' http://flo/api/v1/sources
check "flo-worker reads it" await 60 bash -c 'compgen -G "/var/lib/flo/published/as-data-*.csv"'
in_force() { is "$(curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["settings"])')" "$(pg 'SELECT max(version) FROM settings_version')"; }
check "the collector has the newest settings" await 90 in_force

section "an hour of flows"
check "they are sent" /opt/flo/bin/flogen send /root/import.toml --loopback --to 127.0.0.1:2055 --out $sent
check "every flow is stored once" await 120 flows_all
note "flo must show $(flows_truth), and has $(flows_stored)"

section "the same totals on the command line"
total() { flo top apps --from "$from" --to "$to" --measure "$1" -o json | python3 -Ic 'import json, sys; t = json.load(sys.stdin)["total"]; print(int(t["in"] + t["out"]))'; }
truth() { python3 -Ic 'import json, sys; print(json.load(open("/root/flows/truth.json"))["total"][sys.argv[1]])' "$1"; }
for measure in bytes packets flows; do check "$measure: $(truth $measure)" is "$(total $measure)" "$(truth $measure)"; done
# The planted host sent the most. A flow between two sites stands with the host that sent it.
busy=$(python3 -Ic 'import json; h = json.load(open("/root/flows/truth.json"))["hosts"]; print(max(h, key=lambda k: h[k]["out"]["bytes"]))')
first() { flo top hosts --from "$from" --to "$to" --measure bytes -o json | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["rows"][0]["key"][0]["id"])'; }
check "the busiest host is $busy" is "$(first)" "$busy"
of_host() { flo top hosts --host "$busy" --from "$from" --to "$to" --measure bytes -o json | python3 -Ic 'import json, sys; t = json.load(sys.stdin)["total"]; print(int(t["in"]), int(t["out"]))'; }
check "with the bytes of the truth file" is "$(of_host)" "$(python3 -Ic 'import json, sys; h = json.load(open("/root/flows/truth.json"))["hosts"][sys.argv[1]]; print(h["in"]["bytes"], h["out"]["bytes"])' "$busy")"

# What the browser needs to know, and an account for each role.
for role in operator read-only; do
    name=${role/read-only/reader}
    check "an account with the role $role" flo user add "$name" --name "Example $name" --role $role
    id=$(pg "SELECT id FROM account WHERE sign_in = '$name'")
    check "with a password that the browser knows" socket -X PUT -d "{\"password\":\"$PASSWORD\",\"must_change\":false}" "http://flo/api/v1/accounts/$id/password"
done
printf '{"from": "%s", "to": "%s", "name": "jsmith", "password": "%s", "busy": "%s"}\n' "$from" "$to" "$PASSWORD" "$busy" >$sent/pilot.json
finish
