#!/usr/bin/env bash
# Makes the package: build-deb.sh [FOLDER], by default dist. It needs Go, Node.js and git, and the Internet once, for the
# modules. The programs are static, so the host that builds them does not matter.
#
#   VERSION_OVERRIDE=1.2.3    another version than VERSION. For tests of an update only: tools/release refuses it
#   FLO_SKIP_WEB=1            without building the web pages again
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
nfpm=github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2
out=$(realpath -m "${1:-dist}")
version=${VERSION_OVERRIDE:-$(cat VERSION)}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || { echo "build-deb: \"$version\" is not a version such as 1.2.3 or 1.2.3-rc.1" >&2; exit 2; }
SOURCE_DATE_EPOCH=$(git log -1 --format=%ct)
FLO_DEB_VERSION=${version/-rc./\~rc.}
mkdir -p dist "$out"
name=$(mktemp -d dist/stage.XXXXXXXX)
name=${name#dist/stage.}
trap 'rm -rf "dist/stage.${name:?}"' EXIT
stage=$PWD/dist/stage.$name
export SOURCE_DATE_EPOCH FLO_DEB_VERSION FLO_STAGE=$stage CGO_ENABLED=0 GOOS=linux GOARCH=amd64

[ -n "${FLO_SKIP_WEB:-}" ] || VITE_PACKAGE=1 make web-build
# The number of a test release stands in the programs too.
echo "$version" >"$stage/VERSION"
printf '{"Replace": {"%s/VERSION": "%s/VERSION"}}\n' "$PWD" "$stage" >"$stage/overlay.json"
mkdir -p "$stage/bin" "$stage/share/licenses"
go build -trimpath -ldflags '-s -w' -overlay "$stage/overlay.json" -o "$stage/bin/" ./cmd/...

cp packaging/config.toml packaging/release-signers packaging/nginx/flo.conf packaging/nginx/flo-path.conf "$stage/share/"
cp -r packaging/keys "$stage/share/keys"
# The license and notice files of everything inside the programs and the pages.
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/... | sort -u | while read -r module dir; do
    mkdir -p "$stage/share/licenses/$module"
    find "$dir" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'NOTICE*' -o -iname 'COPYING*' \) -exec install -m 0644 -t "$stage/share/licenses/$module" {} +
done
cp "$(go env GOROOT)/LICENSE" "$stage/share/licenses/go.txt"
node -p 'Object.keys(require("./web/package.json").dependencies).join("\n")' | while read -r package; do
    mkdir -p "$stage/share/licenses/npm/$package"
    find "web/node_modules/$package" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'NOTICE*' \) -exec install -m 0644 -t "$stage/share/licenses/npm/$package" {} +
done
find "$stage/share/licenses" -type d -empty -delete
cp packaging/etc/copyright "$stage/copyright"
{
    echo "flo ($FLO_DEB_VERSION) stable; urgency=medium"
    printf '\n  * CHANGELOG.md of the project says what changed:\n    https://github.com/robert-patrick-texas/flo\n\n'
    echo " -- $(sed -n 's/^maintainer: //p' packaging/nfpm.yaml)  $(LC_ALL=C date -Rud "@$SOURCE_DATE_EPOCH")"
} | gzip -9n >"$stage/changelog.gz"
find "$stage" -exec touch -hd "@$SOURCE_DATE_EPOCH" {} +

# GitHub writes a dot for a ~ in the name of a file, and then the name in SHA256SUMS is another one.
deb=$out/flo_${version}_amd64.deb
GOOS='' GOARCH='' go run "$nfpm" package --config packaging/nfpm.yaml --packager deb --target "$deb"
echo "$deb"
