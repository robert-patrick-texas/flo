#!/usr/bin/env bash
# The end of the demo, after the browser: demo.sh. Nothing of it stays.
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh

section "the own network again"
refused "no log has a warning" bash -c 'journalctl -u flo-api -u flo-worker -p warning --no-pager | grep -v "No entries"'
sed 's/^/      /' /root/refused.log
check "flo demo off" flo demo off
check "the version says so" bash -c 'curl -sf --unix-socket /run/flo/api.sock http://flo/api/v1/version | grep -q "\"demo\":false"'
began=$(date +%s)
check "flo demo shows it again" flo demo --yes
check "at once" test $(($(date +%s) - began)) -lt 5
check "flo demo remove" flo demo remove
check "no settings database" is "$(pg "SELECT count(*) FROM pg_database WHERE datname = 'flo_demo'")" 0
check "no flow database" is "$(ch -q "SELECT count() FROM system.databases WHERE name = 'flo_demo'")" 0
check "no published settings" test -z "$(ls -A /var/lib/flo/published/demo)"
finish
