#!/usr/bin/env bash
# PT-14: flo self-update from one release to the next and back, and a release that fails, on a clean Ubuntu 26.04 while
# flows arrive. Everything is real but GitHub, and the container has no network. It needs Docker and takes about 6 minutes.
#
#   90.1.0   this source, and its flo setup gives the user of ClickHouse one right less
#   90.2.0   with a higher format of the settings file and of the spool, a new column in the flow database, and a new table
#            and a new column in the settings database, and a change in a file of the package that an admin has edited
#   90.3.0   the same, and its flo-worker ends right after its start
#
#   KEEP=1   leaves the container and its image, to look into it. Remove both by name: flo-pt14-N, flo-package-test:pt14-N
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../../.." && pwd)
run=$$
name=flo-pt14-$run
image=flo-package-test
work=$root/dist/.pt14.$run # Go looks into no folder with a dot: else ./... of a check beside this takes the copies of the source in

# shellcheck disable=SC2329 # the trap calls it
clean() {
    [ -n "${KEEP:-}" ] || docker rm -f "flo-pt14-${run:?}" >/dev/null 2>&1 || true
    docker rmi "flo-package-test:pt14-${run:?}" >/dev/null 2>&1 || true
    rm -rf "$root/dist/.pt14.${run:?}"
}
trap clean EXIT
mkdir -p "$work/tls" "$work/github"

# replace FILE OLD NEW: the test stops when the source no longer has the text.
replace() {
    grep -qF -- "$2" "$1" || { echo "pt14: $1 has no \"$2\" any more: correct run.sh" >&2; exit 1; }
    python3 -Ic 'import sys; p, old, new = sys.argv[1:]; s = open(p).read(); open(p, "w").write(s.replace(old, new, 1))' "$1" "$2" "$3"
}

# A key for this run only. A real release is signed by the maintainer, and never by a test.
ssh-keygen -q -t ed25519 -N '' -C 'test key' -f "$work/key"

# release VERSION: builds a package from a changed copy of the source, and signs it.
release() {
    local version=$1 src=$work/src-$1 out=$work/github/v$1
    mkdir -p "$src" "$out"
    (cd "$root" && git ls-files -z -co --exclude-standard | tar --null --ignore-failed-read -T - -c) | tar -x -C "$src"
    [ ! -d "$root/web/build" ] || cp -r "$root/web/build" "$src/web/build"
    [ ! -d "$root/web/node_modules" ] || ln -s "$root/web/node_modules" "$src/web/node_modules"
    echo "$version" >"$src/VERSION"
    echo "flo-release namespaces=\"flo-release\" $(cut -d' ' -f1,2 "$work/key.pub")" >"$src/packaging/release-signers"
    if [ "$version" = 90.1.0 ]; then
        replace "$src/internal/chstore/store.go" ', "SELECT ON system.detached_parts"' ''
        replace "$src/internal/chstore/store.go" 'ReaderRights = []string{"SELECT ON system.parts"}' 'ReaderRights = []string{}'
    else
        replace "$src/internal/model/settings.go" 'SettingsFormat = 1' 'SettingsFormat = 2'
        replace "$src/internal/spool/file.go" $'\tformat = 1' $'\tformat = 2'
        echo 'CREATE TABLE later (n integer); ALTER TABLE site ADD COLUMN later text;' >"$src/contract/postgres/0990_later.sql"
        echo 'ALTER TABLE flow ADD COLUMN IF NOT EXISTS later UInt8 DEFAULT 0;' >"$src/contract/clickhouse/0990_later.sql"
        echo "# of $version" >>"$src/packaging/etc/needrestart.conf"
    fi
    if [ "$version" = 90.3.0 ]; then
        replace "$src/cmd/flo-worker/main.go" 'func main() {' 'func main() { panic("made to fail for PT-14");'
    fi
    (cd "$src" && git init -q && git add -A && git -c user.name=test -c user.email=test@example.com commit -qm test &&
        FLO_SKIP_WEB=1 packaging/build-deb.sh "$out" >/dev/null && CGO_ENABLED=0 go build -o "$work/change-$version" ./internal/update/pt14/change)
    (cd "$out" && sha256sum ./*.deb | sed 's| \./| |' >SHA256SUMS && ssh-keygen -q -Y sign -f "$work/key" -n flo-release SHA256SUMS 2>/dev/null)
    echo "The notes of $version." >"$out/notes.md"
}
echo "builds three releases"
[ -d "$root/web/build" ] || make -C "$root" --silent web-build
release 90.1.0

(cd "$work/tls" && openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj '/CN=Test CA' -keyout ca.key -out ca.pem &&
    openssl req -newkey rsa:2048 -nodes -subj '/CN=api.github.com' -keyout key.pem -out req.pem &&
    openssl x509 -req -in req.pem -CA ca.pem -CAkey ca.key -days 2 -extfile <(echo 'subjectAltName=DNS:api.github.com') -out cert.pem) 2>/dev/null
rm "$root/dist/.pt14.${run:?}/tls/ca.key"
cp "$here/github.py" "$here/inside.sh" "$work/"

if [ -n "${FLO_TEST_IMAGE:-}" ]; then # as in packaging/tests/run.sh
    docker tag "$FLO_TEST_IMAGE" "$image:pt14-$run"
else
    docker build --quiet --network host -t "$image:cache" -t "$image:pt14-$run" "$root/packaging/container" >/dev/null
fi
# The other two are built while the first one is installed. inside.sh waits for each of them.
(release 90.2.0 && release 90.3.0) >"$work/build.log" 2>&1 || { cat "$work/build.log" >&2; echo failed >"$work/build.failed"; } &
docker run --detach --name "$name" --privileged --cgroupns=private --network none --tmpfs /run --tmpfs /run/lock \
    -v "$root/packaging/tests:/test:ro" -v "$root/docs/operations:/guides:ro" -v "$work:/pt14:ro" "$image:pt14-$run" >/dev/null
for _ in $(seq 60); do
    state=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true)
    case $state in running | degraded) break ;; esac
    sleep 1
done
docker exec "$name" bash /pt14/inside.sh
