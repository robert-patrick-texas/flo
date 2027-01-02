#!/usr/bin/env bash
# The packages that one machine on GitHub tests with databases, on one line: db-part.sh demo|api|questions|storage|others
# "others" has every package that no other part names, so none can be left out.
# "questions", "storage" and "api" have two halves, for two machines: questions-1 and questions-2, and so on. The second one has all that the first
# one does not, so nothing can fall between them.
set -euo pipefail

declare -A parts=(
    [demo]='/internal/(demo|flogen|insight/.*)$'
    [api]='/internal/(api|setup|settings|imports|connect)$'
    [questions]='/internal/query$'
    [storage]='/internal/(chstore|exporter|migrate|jobs/.*)$'
)
tests='ByTheTableAndByTheRecords|HostPairs|OfAPair' # a few long tests, with half of the work
declare -A first=([storage]='/internal/jobs/(servercount|chores)$' [api]='/internal/api$') # the packages of a first half
part=${1:-} half=
case $part in
questions-1) printf "%s " "-run '$tests'" && part=questions ;;
questions-2) printf "%s " "-skip '$tests'" && part=questions ;;
storage-1 | storage-2 | api-1 | api-2) half=${part#*-} part=${part%-*} ;;
esac
# cmd/flod needs no database: the job go tests it, and its tests under load want the processors for themselves.
packages=$(go list ./... | grep -v '/cmd/flod$')
if [ "$part" = others ]; then
    for p in "${parts[@]}"; do packages=$(grep -vE "$p" <<<"$packages"); done
elif [ -n "$part" ] && [ -n "${parts[$part]:-}" ]; then
    packages=$(grep -E "${parts[$part]}" <<<"$packages")
    case $half in
    1) packages=$(grep -E "${first[$part]}" <<<"$packages") ;;
    2) packages=$(grep -vE "${first[$part]}" <<<"$packages") ;;
    esac
else
    echo "db-part.sh: demo, api, questions, storage or others. Or a half of questions, storage or api, such as api-1" >&2
    exit 2
fi
tr '\n' ' ' <<<"$packages"
