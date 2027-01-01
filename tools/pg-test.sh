#!/usr/bin/env bash
# Starts and stops a PostgreSQL for one run of tests. It lives in memory and never waits for a disk, and it takes 1,000 connections: so many
# tests work at the same time, and no other run is in their way. It proves nothing about a loss of power.
#
#   pg-test.sh start <name>   prints what goes into FLO_TEST_POSTGRES
#   pg-test.sh stop  <name>   removes its data too
set -euo pipefail

fail() { echo "pg-test: $*" >&2; exit 1; }
[ $# -eq 2 ] || { sed -n '2,6s/^# \{0,1\}//p' "$0" >&2; exit 2; }
action=$1 run=$2
[[ $run =~ ^[a-z][a-z0-9-]*$ ]] || fail "the name is a word such as store, not \"$run\""
home=/dev/shm/flo-test-pg-$run
programs=$(printf '%s\n' /usr/lib/postgresql/*/bin | sort -V | tail -n 1)
[ -x "$programs/initdb" ] || fail "PostgreSQL is not installed: apt install postgresql"

gone() {
    "$programs/pg_ctl" -D "$home/data" -m immediate stop >/dev/null 2>&1 || true
    rm -rf "/dev/shm/flo-test-pg-${run:?}"
}

case $action in
start)
    [ ! -e "$home" ] || fail "$home exists: run \"$0 stop $run\" first"
    mkdir -m 700 "$home"
    trap gone EXIT # until it stands: half a server helps nobody
    "$programs/initdb" -D "$home/data" -U postgres -A trust -E UTF8 --locale C.UTF-8 --no-sync >"$home/log" 2>&1 || { tail -n 20 "$home/log" >&2; fail "no cluster"; }
    "$programs/pg_ctl" -D "$home/data" -w -l "$home/log" -o "-k $home -c listen_addresses= -c max_connections=1000 -c shared_buffers=1GB \
        -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c wal_level=minimal -c max_wal_senders=0" start >/dev/null || { tail -n 20 "$home/log" >&2; fail "it does not start"; }
    # A plain role, as on a server: it may make databases, and nothing more. It has the name of the person, as the programs that tests start expect.
    "$programs/createuser" -h "$home" -U postgres --createdb "$(id -un)"
    trap - EXIT
    echo "host=$home dbname=postgres"
    ;;
stop)
    gone
    ;;
*) fail "start or stop, and not \"$action\"" ;;
esac
