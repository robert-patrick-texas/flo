#!/usr/bin/env bash
# Builds what a release holds, in dist/: the package, and the list of what is inside it. release.py runs this.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
version=$(cat VERSION)
make deb
go run ./tools/release/sbom "dist/flo_${version/-rc./\~rc.}_amd64.deb" >dist/flo-sbom.cdx.json
echo "release: dist/flo-sbom.cdx.json"
