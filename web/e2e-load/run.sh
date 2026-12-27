#!/bin/sh
# Writes tests/load/pages.json: what each page asks. make load-pages runs it, in a container with no network.
set -eu
cd "$(dirname "$0")/../.."
version=$(node -p "require('./web/package-lock.json').packages['node_modules/playwright-core'].version")
exec docker run --rm --init --network none --shm-size 1g --user "$(id -u):$(id -g)" --env HOME=/tmp \
    --volume "$PWD:/work" --workdir /work/web "mcr.microsoft.com/playwright:v$version" \
    ./node_modules/.bin/playwright test --config playwright.load.config.ts
