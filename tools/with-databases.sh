#!/usr/bin/env bash
# Runs a command with a PostgreSQL and a ClickHouse of its own, and stops both afterward, also when the command fails or somebody stops it.
#
#   with-databases.sh [--memory] <name> <port> <memory> <cpus> command...
#
# --memory keeps the data of ClickHouse in memory too. Not for a test that kills or stops ClickHouse, or that fills its disk.
# FLO_TEST_KEEP=1 leaves both with their data, and the next run with FLO_TEST_KEEP=1 uses them again.
set -euo pipefail

in_memory=; if [ "${1:-}" = --memory ]; then in_memory=1; shift; fi
[ $# -ge 5 ] || { sed -n '2,7s/^# \{0,1\}//p' "$0" >&2; exit 2; }
run=$1 port=$2 memory=$3 cpus=$4
shift 4
here=$(cd "$(dirname "$0")" && pwd)

# Each is stopped only when this run started it: a name that is taken belongs to somebody else.
started=()
# shellcheck disable=SC2329 # the trap calls it
stop() { [ -n "${FLO_TEST_KEEP:-}" ] || for what in "${started[@]}"; do "$here/$what-test.sh" stop "$run" || true; done; }
trap stop EXIT
trap 'exit 143' TERM INT HUP
if [ -n "${FLO_TEST_KEEP:-}" ] && [ -e "/dev/shm/flo-test-pg-$run" ] && docker start "flo-$run-ch" >/dev/null 2>&1; then
    echo "the databases of $run are there already, with their data"
    postgres="host=/dev/shm/flo-test-pg-$run dbname=postgres"
else
    postgres=$("$here/pg-test.sh" start "$run") && started+=(pg)
    FLO_TEST_IN_MEMORY=$in_memory "$here/ch-test.sh" start "$run" "$port" "$memory" "$cpus" && started+=(ch)
    [ "${#started[@]}" = 2 ] || exit 1
fi
# The tests read this, so that Go takes no result from its cache that other databases gave, or the same ones with other settings.
versions="$(docker inspect -f '{{.Image}}' "flo-$run-ch") $(psql --version) $(cat "$here"/{ch-test.xml,ch-test.sh,pg-test.sh,with-databases.sh} | sha256sum)"
status=0
FLO_TEST_DB=1 FLO_TEST_VERSIONS=$versions FLO_TEST_POSTGRES=$postgres FLO_TEST_CLICKHOUSE=127.0.0.1:$port "$@" || status=$?
[ -z "${FLO_TEST_KEEP:-}" ] || echo "the databases of $run stay, with their data. To remove them: tools/pg-test.sh stop $run; tools/ch-test.sh stop $run"
exit "$status"
