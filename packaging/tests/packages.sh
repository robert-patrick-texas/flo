#!/usr/bin/env bash
# packages.sh DIR: the two packages that run.sh tests: the release of now, and a later one that is the same but for its number.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
mkdir -p "$1"
"$root/packaging/build-deb.sh" "$1" >/dev/null
mv "$1/flo_$(cat "$root/VERSION")_amd64.deb" "$1/flo.deb"
FLO_SKIP_WEB=1 VERSION_OVERRIDE=99.0.0 "$root/packaging/build-deb.sh" "$1" >/dev/null
mv "$1/flo_99.0.0_amd64.deb" "$1/flo-later.deb"
