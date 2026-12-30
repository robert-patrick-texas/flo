#!/bin/sh
# Runs the browser tests in a container with no network:  web/e2e/run.sh [arguments of playwright test]
#
# A container that starts or stops on a Docker bridge changes the network of the host, and a browser on
# the host then drops its requests. In here nothing outside can upset a test, and no test reaches outside.
set -eu
cd "$(dirname "$0")/../.."
# An old mock API answers by an old contract. When nothing changed, this takes a second.
go build -trimpath -o bin/ ./tools/mockapi
version=$(node -p "require('./web/package-lock.json').packages['node_modules/playwright-core'].version")
exec docker run --rm --init --network none --shm-size 1g --user "$(id -u):$(id -g)" --env HOME=/tmp \
    --volume "$PWD:/work" --workdir /work/web "mcr.microsoft.com/playwright:v$version" \
    ./node_modules/.bin/playwright test "$@"
