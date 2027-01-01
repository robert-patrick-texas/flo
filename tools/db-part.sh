#!/usr/bin/env bash
# The packages that one machine on GitHub tests with databases, on one line: db-part.sh demo|api|questions|storage|others
# "others" has every package that no other part names, so none can be left out.
# questions-1 and questions-2 are the two halves of "questions", for two machines: what the first one runs by its name, the second one skips.
set -euo pipefail

declare -A parts=(
    [demo]='/internal/(demo|flogen|insight/.*)$'
    [api]='/internal/(api|setup|settings|imports|connect)$'
    [questions]='/internal/query$'
    [storage]='/internal/(chstore|exporter|migrate|jobs/.*)$'
)
half='ByTheTableAndByTheRecords|HostPairs|OfAPair' # a few long tests, with half of the work
part=${1:-}
case $part in
questions-1) printf "%s " "-run '$half'" && part=questions ;;
questions-2) printf "%s " "-skip '$half'" && part=questions ;;
esac
# cmd/flod needs no database: the job go tests it, and its tests under load want the processors for themselves.
packages=$(go list ./... | grep -v '/cmd/flod$')
if [ "$part" = others ]; then
    for p in "${parts[@]}"; do packages=$(grep -vE "$p" <<<"$packages"); done
elif [ -n "$part" ] && [ -n "${parts[$part]:-}" ]; then
    packages=$(grep -E "${parts[$part]}" <<<"$packages")
else
    echo "db-part.sh: demo, api, questions, questions-1, questions-2, storage or others" >&2
    exit 2
fi
tr '\n' ' ' <<<"$packages"
