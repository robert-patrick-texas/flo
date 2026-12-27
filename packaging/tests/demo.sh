#!/usr/bin/env bash
# The demo network on an installed flo (M3): fill it, see it everywhere, and see that it goes on. run.sh then opens every page of it in a
# browser (web/e2e-demo), and demo-off.sh takes it away.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "install and set up"
check "the package installs" install_flo
check "flo setup prepares the server" setup_flo
socket() { curl -sf --unix-socket /run/flo/api.sock -H 'Content-Type: application/json' "$@"; }
refused "the demo is not there yet" socket -X PUT -d '{"enabled":true}' http://flo/api/v1/demo

section "flo demo"
check "it fills and shows the demo" flo demo --yes
sed 's/^/      /' /root/check.log

section "what people see"
check "the version says so" bash -c 'curl -sf --unix-socket /run/flo/api.sock http://flo/api/v1/version | grep -q "\"demo\":true"'
check "the numbers say that it is the demo" bash -c 'flo top apps --last 24h | grep -q "demo network"'
check "flo status is about the own network" bash -c 'flo status | grep -q "This is your own network"'
check "the real network has no site" is "$(pg 'SELECT count(*) FROM site')" 0
check "the real flow database has no flow" is "$(ch -q 'SELECT count() FROM flo.flow')" 0
newest() { ch -q 'SELECT toUnixTimestamp(max(time)) FROM flo_demo.collector_1m'; }
before=$(newest)
later() { [ "$(newest)" -gt "$before" ]; }
check "flo-worker adds the traffic of each minute" await 150 later

# What the browser needs to know: a day of the demo, and the host that sends too much there every third day.
day=$(date -u -d yesterday +%Y-%m-%d) busy=$(flo top hosts --site S03 --last 7d --limit 1 -o json | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["rows"][0]["key"][0]["id"])')
mkdir -p /root/flows
echo '{}' >/root/flows/truth.json
printf '{"from": "%sT05:00:00Z", "to": "%sT05:00:00Z", "name": "jsmith", "password": "%s", "busy": "%s"}\n' "$day" "$(date -u +%Y-%m-%d)" "$PASSWORD" "$busy" >/root/flows/pilot.json
finish
