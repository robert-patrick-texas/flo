#!/usr/bin/env bash
# The packages that one machine on GitHub tests with databases, on one line: db-part.sh demo|api|questions|storage|others
# "others" has every package that no other part names, so none can be left out.
set -euo pipefail

declare -A parts=(
    [demo]='/internal/(demo|flogen|insight/.*)$'
    [api]='/internal/(api|setup|settings|imports|connect)$'
    [questions]='/internal/query$'
    [storage]='/internal/(chstore|exporter|migrate|jobs/.*)$'
)
part=${1:-}
# cmd/flod needs no database: the job go tests it, and its tests under load want the processors for themselves.
packages=$(go list ./... | grep -v '/cmd/flod$')
if [ "$part" = others ]; then
    for p in "${parts[@]}"; do packages=$(grep -vE "$p" <<<"$packages"); done
elif [ -n "$part" ] && [ -n "${parts[$part]:-}" ]; then
    packages=$(grep -E "${parts[$part]}" <<<"$packages")
else
    echo "db-part.sh: demo, api, questions, storage or others" >&2
    exit 2
fi
tr '\n' ' ' <<<"$packages"
