#!/usr/bin/env bash
# packages.sh DIR [one]: the packages that run.sh tests: the release of now, and without "one" a later one too, which is the same but for its number.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
mkdir -p "$1"
"$root/packaging/build-deb.sh" "$1" >/dev/null
mv "$1/flo_$(cat "$root/VERSION")_amd64.deb" "$1/flo.deb"
[ "${2:-}" != one ] || exit 0
FLO_SKIP_WEB=1 VERSION_OVERRIDE=99.0.0 "$root/packaging/build-deb.sh" "$1" >/dev/null
mv "$1/flo_99.0.0_amd64.deb" "$1/flo-later.deb"
