#!/usr/bin/env bash
# The update from the newest PUBLISHED release to a package of this tree, while flows arrive: one that passes, with the way back by hand and forward
# again, and one that fails and goes back by itself. Each on a clean Ubuntu 26.04 of its own, with no network. It takes about 8 minutes.
# The release comes from GitHub, so this needs the Internet: the night runs it, and no push.
#
#   FLO_PUBLISHED=DIR   takes the three files of a release from there, and downloads nothing
#   KEEP=1              leaves the containers, to look into them
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../../.." && pwd)
run=$$
image=flo-package-test:published-$run
work=$root/dist/published.$run

# shellcheck disable=SC2329 # the trap calls it
clean() {
    [ -n "${KEEP:-}" ] || docker rm -f "flo-published-${run:?}-passes" "flo-published-${run:?}-fails" >/dev/null 2>&1 || true
    docker rmi "flo-package-test:published-${run:?}" >/dev/null 2>&1 || true
    rm -rf "$root/dist/published.${run:?}"
}
trap clean EXIT
trap 'exit 143' TERM INT HUP
mkdir -p "$work/old" "$work/new"

if [ -n "${FLO_PUBLISHED:-}" ]; then
    cp "$FLO_PUBLISHED"/* "$work/old/"
else
    page=https://github.com/robert-patrick-texas/flo/releases
    tag=$(curl -fsSLI --retry 3 -o /dev/null -w '%{url_effective}' "$page/latest"); tag=${tag##*/}
    for file in "flo_${tag#v}_amd64.deb" SHA256SUMS SHA256SUMS.sig; do curl -fsSL --retry 3 -o "$work/old/$file" "$page/download/$tag/$file"; done
fi
old=$(basename "$work"/old/flo_*_amd64.deb _amd64.deb); old=${old#flo_}
new=${old%.*}.$((${old##*.} + 90)) # later than any release of this line
echo "from the published $old to this tree, as $new"

FLO_SKIP_WEB=1 VERSION_OVERRIDE=$new "$root/packaging/build-deb.sh" "$work/new" >/dev/null
# A key for this run only, which the servers trust by one more line.
ssh-keygen -q -t ed25519 -N '' -C 'test key' -f "$work/key"
(cd "$work/new" && sha256sum "flo_${new}_amd64.deb" >SHA256SUMS && ssh-keygen -q -Y sign -f "$work/key" -n flo-release SHA256SUMS 2>/dev/null)
echo "flo-release namespaces=\"flo-release\" $(cut -d' ' -f1,2 "$work/key.pub")" >"$work/new/signer"
cp "$work/old/flo_${old}_amd64.deb" "$work/flo.deb"
docker build --quiet --network host -t flo-package-test:cache -t "$image" "$root/packaging/container" >/dev/null

one() {
    local name=flo-published-$run-$1
    docker run --detach --name "$name" --privileged --cgroupns=private --network none --tmpfs /run --tmpfs /run/lock -e OLD="$old" -e NEW="$new" \
        -v "$root/packaging/tests:/test:ro" -v "$root/testdata/scenarios:/scenarios:ro" -v "$root/docs/operations:/guides:ro" -v "$work:/dist:ro" "$image" >/dev/null
    for _ in $(seq 60); do case $(docker exec "$name" systemctl is-system-running 2>/dev/null || true) in running | degraded) break ;; esac; sleep 1; done
    docker exec "$name" bash "/test/published/$1.sh"
}
one passes >"$work/passes.log" 2>&1 & passes=$!
one fails >"$work/fails.log" 2>&1 & fails=$!
code=0
wait "$passes" || code=1
wait "$fails" || code=1
cat "$work/passes.log" "$work/fails.log"
exit "$code"
