# Shared by the tests of the package. Each one runs inside a clean Ubuntu 26.04 container, as root, with no network.
# shellcheck shell=bash
export DEBIAN_FRONTEND=noninteractive
failures=0
pass() { printf 'PASS  %s\n' "$*"; }
fail() { printf 'FAIL  %s\n' "$*"; failures=$((failures + 1)); }
check() { local what=$1; shift; if "$@" >/root/check.log 2>&1; then pass "$what"; else fail "$what"; tail -12 /root/check.log | sed 's/^/      /'; fi; }
refused() { local what=$1; shift; if "$@" >/root/refused.log 2>&1; then fail "$what"; else pass "$what"; fi; }
section() { printf '\n== %s (%s)\n' "$*" "$(date +%T)"; }
note() { printf 'NOTE  %s\n' "$*"; }
finish() { section summary; if [ "$failures" = 0 ]; then echo "all checks passed"; else echo "$failures check(s) FAILED"; exit 1; fi; }
await() { local n=$1; shift; for _ in $(seq "$((n * 5))"); do "$@" >/dev/null 2>&1 && return 0; sleep 0.2; done; return 1; }
version() { dpkg-query -W -f='${Version}' "$1" 2>/dev/null; }
is() { [ "$1" = "$2" ] || { echo "is \"$1\", and should be \"$2\""; return 1; }; }

pg() { runuser -u postgres -- psql -XqAt -p "$(pg_lsclusters -h | awk '$1==19&&$2=="main"{print $3}')" -d "${DB:-flo}" -v ON_ERROR_STOP=1 -c "$1"; }
# As flo-worker does it: the owner of the tables is the role flo.
as_flo() { runuser -u flo-worker -- psql -XqAt "host=/var/run/postgresql dbname=flo options='-c role=flo'" -v ON_ERROR_STOP=1 -c "$1"; }
ch() { env CLICKHOUSE_USER=flo CLICKHOUSE_PASSWORD="$(cat /etc/flo/clickhouse.password)" clickhouse-client --host 127.0.0.1 --port "${CH_PORT:-9000}" "$@"; }

# guide PAGE BLOCK runs the commands of a guide, word for word: the block after the line <!-- test: BLOCK -->. The input is
# what a person would type. A server has sudo, and this container is root already. As sudo does, it drops the variables of the
# person, such as EDITOR.
# shellcheck disable=SC2016 # the script expands it
printf '#!/bin/sh\nexec env -i PATH="$PATH" HOME=/root LANG=C.UTF-8 "$@"\n' >/usr/local/bin/sudo
chmod 755 /usr/local/bin/sudo
guide() {
    awk -v mark="<!-- test: $2 -->" '$0 == mark {p = 1; next} p == 1 && /^```/ {p = 2; next} p == 2 && /^```/ {exit} p == 2' "/guides/$1.md" >"/root/step-$2.sh"
    [ -s "/root/step-$2.sh" ] || { echo "the guide $1 has no block $2"; return 1; }
    (cd /root && bash -euo pipefail "/root/step-$2.sh")
}
PASSWORD='correct horse battery staple 7'
install_flo() { cp "${1:-/dist/flo.deb}" /root/flo_package_amd64.deb && guide install install; }
setup_flo() { printf 'y\njsmith\nJo Smith\n%s\n' "$PASSWORD" | guide install setup; }

# A made-up network, in /root/flows. flows_send lets it send from now on. flows_truth and flows_stored then give the same three numbers.
flows_files() { # flows_files MINUTES RATE
    cat >/root/flows.toml <<TOML
about = "Flows for the tests of the package"
seed = 7
from = 2026-12-14T10:00:00Z
minutes = $1

[network]
centers = 2
gateways = 1
sites = 10

[traffic]
records_per_second = $2
ipv6 = 0.25
TOML
    /opt/flo/bin/flogen files /root/flows.toml --now --loopback --out /root/flows >/dev/null
}
# Brings the network in as a person does: a file for each kind.
import_network() {
    local kind
    for kind in sites organizations routers interfaces circuits ranges labels published-servers connections; do
        [ -e "/root/flows/$kind.csv" ] || continue
        flo import "$kind" "/root/flows/$kind.csv" --yes || return 1
        # As if the routers were registered a day ago: a router has its interfaces since then, and not only from now on.
        [ "$kind" != routers ] || pg "UPDATE router SET created_at = created_at - interval '1 day'"
    done
    await 90 settings_in_force
}
settings_in_force() { is "$(curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["settings"])')" "$(pg 'SELECT max(version) FROM settings_version')"; }
# For the tests of the settings themselves: the network is not in the settings database, and only flod knows it. flo-worker puts the
# published file right within a minute, so these tests do that at once or go on with the copy that flod has.
flows_begin() { # flows_begin MINUTES RATE
    flows_files "$1" "$2"
    # These settings take the place of those that flo published: the routers of the made-up network are in them. The number
    # is higher, as if people had changed things since.
    sed -i '0,/"version": *[0-9]*/s//"version":50/' /root/flows/settings.json
    systemctl stop flod
    rm -f /var/lib/flo/collector/settings.json /var/lib/flo/collector/as-data.csv
    install -m 0640 -o flo-worker -g flo -t /var/lib/flo/published /root/flows/settings.json /root/flows/as-data.csv
    systemctl start flod
    flows_send
}
flows_send() {
    systemd-run --quiet --unit flows -p Type=exec -p StandardOutput=file:/root/flows.log -p StandardError=file:/root/flows.log \
        /opt/flo/bin/flogen send /root/flows.toml --now --loopback --out /root/flows
}
flows_end() { await "$1" bash -c '! systemctl is-active -q flows' && await 60 flows_all; }
# Flows, bytes and packets that count once.
flows_truth() { python3 -Ic 'import json; t = json.load(open("/root/flows/truth.json"))["total"]; print(t["flows"], t["bytes"], t["packets"])'; }
flows_stored() { ch -q "SELECT count(), sum(bytes), sum(packets) FROM flo.flow WHERE mark = 1 FORMAT TSV" | tr '\t' ' '; }
flows_all() { is "$(flows_stored)" "$(flows_truth)"; }

nightly() { # what a night does: the services of both timers. It fails when nothing ran.
    local log=/var/log/unattended-upgrades/unattended-upgrades.log lines=0
    [ -f $log ] && lines=$(wc -l <$log)
    rm -f /var/lib/apt/periodic/update-stamp /var/lib/apt/periodic/download-upgradeable-stamp /var/lib/apt/periodic/unattended-upgrades-stamp /var/lib/apt/periodic/upgrade-stamp
    systemctl start apt-daily.service
    systemctl start apt-daily-upgrade.service
    check "the night ran" test "$(wc -l <$log)" -gt "$lines"
}
