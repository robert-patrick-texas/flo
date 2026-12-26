#!/usr/bin/env bash
# Runs a command with a ClickHouse of its own, and stops that ClickHouse afterward, also when the command
# fails.
#
#   with-clickhouse.sh <lane> <port> <memory> <cpus> command...
set -euo pipefail

[ $# -ge 5 ] || { sed -n '2,5s/^# \{0,1\}//p' "$0" >&2; exit 2; }
lane=$1 port=$2 memory=$3 cpus=$4
shift 4
here=$(cd "$(dirname "$0")" && pwd)

"$here/ch-test.sh" start "$lane" "$port" "$memory" "$cpus"
status=0
FLO_TEST_DB=1 FLO_TEST_CLICKHOUSE=127.0.0.1:$port "$@" || status=$?
"$here/ch-test.sh" stop "$lane"
exit "$status"
