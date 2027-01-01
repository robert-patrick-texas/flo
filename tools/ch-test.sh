#!/usr/bin/env bash
# Starts and stops the ClickHouse that tests use.
# It has the host's network, and listens on 127.0.0.1 at one port only.
#
#   ch-test.sh start <name> <port> [memory] [cpus]   memory: 8g, cpus: 8
#   ch-test.sh sql   <name> [clickhouse-client options]
#   ch-test.sh stop  <name>                          removes its data too
set -euo pipefail

usage() { sed -n '2,8s/^# \{0,1\}//p' "$0" >&2; exit 2; }
fail() { echo "ch-test: $*" >&2; exit 1; }

image=clickhouse/clickhouse-server:26.8
here=$(cd "$(dirname "$0")" && pwd)
[ $# -ge 2 ] || usage
action=$1 run=$2
[[ $run =~ ^[a-z][a-z0-9-]*$ ]] || fail "the name is a word such as store, not \"$run\""
name=flo-$run-ch

port_of() { docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$name" | sed -n 's/^FLO_CH_PORT=//p'; }

case $action in
start)
    port=${3:-} memory=${4:-8g} cpus=${5:-8}
    [[ $port =~ ^[0-9]+$ ]] && [ "$port" -ge 19100 ] && [ "$port" -le 22999 ] ||
        fail "give a port from 19100 to 22999"
    [ "$cpus" -le "$(nproc --all)" ] || cpus=$(nproc --all) # Docker refuses more than the host has
    docker container inspect "$name" >/dev/null 2>&1 && fail "$name exists: run \"$0 stop $run\" first"
    [ -z "$(ss -Hltn "sport = :$port")" ] || fail "port $port is in use on this host"
    # In memory it waits for no disk. A stop of the container loses the data then.
    keep=(); [ -z "${FLO_TEST_IN_MEMORY:-}" ] || keep=(--tmpfs /var/lib/clickhouse)
    trap 'docker rm -f -v "$name" >/dev/null 2>&1 || true' EXIT # until it answers
    docker run -d --name "$name" --network host --memory "$memory" --cpus "$cpus" "${keep[@]}" \
        --ulimit nofile=262144:262144 -e FLO_CH_PORT="$port" -e CLICKHOUSE_SKIP_USER_SETUP=1 \
        -v "$here/ch-test.xml:/etc/clickhouse-server/config.d/zz-flo-test.xml:ro" "$image" >/dev/null
    for _ in $(seq 150); do
        if docker exec "$name" clickhouse-client --port "$port" -q 'SELECT 1' >/dev/null 2>&1; then
            trap - EXIT
            echo "$name listens on 127.0.0.1:$port"
            exit 0
        fi
        [ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] || break
        sleep 0.2
    done
    docker logs --tail 20 "$name" >&2
    fail "$name did not answer in 30 seconds: its last lines are above"
    ;;
sql)
    docker container inspect "$name" >/dev/null 2>&1 || fail "$name does not run: start it first"
    shift 2
    exec docker exec -i "$name" clickhouse-client --port "$(port_of)" "$@"
    ;;
stop)
    docker rm -f -v "$name" >/dev/null
    echo "$name is gone, with its data"
    ;;
*) usage ;;
esac
