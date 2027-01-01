# Shared by both updates from a published release. Each runs inside a container that run.sh made, with OLD and NEW as the two versions.
# shellcheck shell=bash
# shellcheck source=packaging/tests/lib.sh
source /test/lib.sh
: "${OLD:?}" "${NEW:?}"
{ install_flo && setup_flo; } >/root/setup.log 2>&1 || { tail -20 /root/setup.log; fail "the published flo does not install"; finish; }
# from FOLDER VERSION: self-update with the files of a release.
from() {
    flo self-update --yes --file "/dist/$1/flo_$2_amd64.deb" --sums "/dist/$1/SHA256SUMS" --sig "/dist/$1/SHA256SUMS.sig" >"/root/$2.log" 2>&1
    local code=$?
    tail -6 "/root/$2.log" | cut -c1-220 | sed 's/^/      /'
    return $code
}
trust() { cat /dist/new/signer >>/opt/flo/share/release-signers; } # a package brings the file without the key of this run
running() { curl -sf --unix-socket /run/flo-collector/control.sock http://flod/status | python3 -Ic 'import json, sys; print(json.load(sys.stdin)["version"])'; }
things() { for t in account site router interface circuit range_entry label organization published_server server dashboard host_name; do echo "$t $(pg "SELECT count(*) FROM $t")"; done; }
healthy() { ! flo doctor | grep "^fault"; }
# The counted bytes of an address, in the records and by its pairs of hosts: in and out together.
of_address() { ch --database flo -q "SELECT sum(bytes) FROM flow WHERE mark = 1 AND (src_addr = toIPv6('::ffff:$1') OR dst_addr = toIPv6('::ffff:$1'))"; }
of_pairs() { ch --database flo -q "SELECT sum(sent + received) FROM host_pair_1h WHERE client = toIPv6('::ffff:$1') OR server = toIPv6('::ffff:$1')"; }
all_counted() { ch --database flo -q "SELECT sum(bytes) FROM flow WHERE mark = 1"; }
all_pairs() { ch --database flo -q "SELECT sum(sent + received) FROM host_pair_1h"; }
# shellcheck disable=SC2154 # passes.sh names the busiest host
paired() { [ "$(of_pairs "$busy")" = "$(of_address "$busy")" ] && [ "$(all_pairs)" = "$(all_counted)" ]; }
busiest() { python3 -Ic 'import json; h = json.load(open("/root/flows/truth.json"))["hosts"]; print(max((a for a in h if ":" not in a and a.startswith("198.1")), key=lambda a: h[a]["in"]["bytes"] + h[a]["out"]["bytes"]))'; }
wrote() { [ "$(ch --database flo -q "SELECT count() FROM collector_1m FINAL WHERE version = '$1' AND time >= toDateTime($2)")" -gt 0 ]; }
section "the published $OLD"
check "it runs" is "$(running)" "$OLD"
check "it takes its own files, so that it can go back" from old "$OLD"
