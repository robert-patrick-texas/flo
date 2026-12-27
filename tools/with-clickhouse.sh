#!/usr/bin/env bash
# Runs a command with a ClickHouse of its own, and stops that ClickHouse afterward, also when the command
# fails.
#
#   with-clickhouse.sh <lane> <port> <memory> <cpus> command...
#
# FLO_TEST_KEEP=1 leaves that ClickHouse with its data, and the next run with FLO_TEST_KEEP=1 uses it again.
set -euo pipefail

[ $# -ge 5 ] || { sed -n '2,7s/^# \{0,1\}//p' "$0" >&2; exit 2; }
lane=$1 port=$2 memory=$3 cpus=$4
shift 4
here=$(cd "$(dirname "$0")" && pwd)

if [ -n "${FLO_TEST_KEEP:-}" ] && docker start "flo-$lane-ch" >/dev/null 2>&1; then
    echo "flo-$lane-ch is there already, with its data"
else
    "$here/ch-test.sh" start "$lane" "$port" "$memory" "$cpus"
fi
status=0
FLO_TEST_DB=1 FLO_TEST_CLICKHOUSE=127.0.0.1:$port "$@" || status=$?
if [ -n "${FLO_TEST_KEEP:-}" ]; then
    echo "flo-$lane-ch stays, with its data. To remove both: tools/ch-test.sh stop $lane"
else
    "$here/ch-test.sh" stop "$lane"
fi
exit "$status"
