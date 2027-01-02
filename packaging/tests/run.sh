#!/usr/bin/env bash
# Tests the package in clean Ubuntu 26.04 containers: run.sh [TEST...], by default all of them. A test is a file beside
# this one, such as install. Each has a container of its own with no network, so nothing leaves it and none is in the way of
# another. The first run fetches the packages of the databases, about 1 GB.
#
# The browser tests of "demo" have two halves, for two machines: demo-1 and demo-2. The second one has all that the first one does not, so
# nothing can fall between them. Each half fills a demo of its own.
#
#   KEEP=1   leaves the containers, to look into them. "docker rm -f" removes one by its name
#   FLO_SKIP_WEB=1   builds the packages without building the web pages again
#   FLO_TEST_PACKAGES=DIR   takes the two packages that packages.sh made there, and builds none
#   FLO_TEST_IMAGE=NAME   takes this image of the test server, and builds none. GitHub makes one each night
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../.." && pwd)
all=(install trouble backup databases update pilot demo)
longest='each name opens the page of its thing' # a test of web/e2e-demo with more than a third of the work
tests=("$@")
[ $# -gt 0 ] || tests=("${all[@]}")
for t in "${tests[@]}"; do [[ " ${all[*]} demo-1 demo-2 " == *" $t "* ]] || { echo "run.sh: there is no test $t: ${all[*]}, or a half: demo-1, demo-2" >&2; exit 2; }; done
run=$$
image=flo-package-test
work=$root/dist/package-test.$run
names=()

# shellcheck disable=SC2329 # the trap calls it
clean() {
    [ -n "${KEEP:-}" ] || for n in "${names[@]}"; do docker rm -f "flo-pt-${n#flo-pt-}" >/dev/null 2>&1 || true; done
    docker rmi "$image:run-$run" >/dev/null 2>&1 || true
    rm -rf "$root/dist/package-test.${run:?}"
}
trap clean EXIT
mkdir -p "$work"

if [ -n "${FLO_TEST_PACKAGES:-}" ]; then
    cp "$FLO_TEST_PACKAGES"/*.deb "$work/"
elif [[ " ${tests[*]} " == *" update "* ]]; then
    "$here/packages.sh" "$work"
else
    "$here/packages.sh" "$work" one # only the test "update" takes the later one
fi
# The shared tag is the cache of the next build. This run uses a tag of its own, which no other run moves.
if [ -n "${FLO_TEST_IMAGE:-}" ]; then
    docker tag "$FLO_TEST_IMAGE" "$image:run-$run"
else
    docker build --quiet --network host -t "$image:cache" -t "$image:run-$run" "$root/packaging/container" >/dev/null
fi

one() {
    local name=flo-pt-$1-$run test=${1%-[12]} only=() state
    case $1 in
    demo-1) only=(--grep "$longest" --output "test-results/$1") ;; # a folder for each half: the browser tests empty theirs as they begin
    demo-2) only=(--grep-invert "$longest" --output "test-results/$1") ;;
    esac
    docker run --detach --name "$name" --privileged --cgroupns=private --network none --tmpfs /run --tmpfs /run/lock \
        -v "$here:/test:ro" -v "$root/testdata/scenarios:/scenarios:ro" -v "$root/docs/operations:/guides:ro" -v "$work:/dist:ro" "$image:run-$run" >/dev/null
    for _ in $(seq 60); do
        state=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true)
        case $state in running | degraded) break ;; esac
        sleep 1
    done
    docker exec "$name" bash "/test/$test.sh"
    [ "$test" != pilot ] || browser "$name" playwright.server.config.ts
    [ "$test" != demo ] || { browser "$name" playwright.demo.config.ts "${only[@]}" && docker exec "$name" bash /test/demo-off.sh; }
}

# The pages of that server, in a browser that shares its network: web/e2e-server, and web/e2e-demo for the demo network.
browser() {
    mkdir -p "$work/$1"
    docker cp "$1:/root/flows/truth.json" "$work/$1/" && docker cp "$1:/root/flows/pilot.json" "$work/$1/"
    version=$(node -p "require('$root/web/package-lock.json').packages['node_modules/playwright-core'].version")
    docker run --rm --init --network "container:$1" --shm-size 1g --user "$(id -u):$(id -g)" --env HOME=/tmp --env "FLO_PILOT=/work${work#"$root"}/$1" \
        --volume "$root:/work" --workdir /work/web "mcr.microsoft.com/playwright:v$version" ./node_modules/.bin/playwright test --config "${@:2}"
}

for t in "${tests[@]}"; do names+=("flo-pt-$t-$run"); done
pids=()
for t in "${tests[@]}"; do
    one "$t" >"$work/$t.log" 2>&1 &
    pids+=($!)
done
failed=0
for i in "${!tests[@]}"; do
    status=ok
    wait "${pids[$i]}" || { status=FAILED; failed=1; }
    printf '\n######## %s: %s\n' "${tests[$i]}" "$status"
    cat "$work/${tests[$i]}.log"
done
exit "$failed"
