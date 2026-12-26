#!/bin/bash
# Runs in the container. Sends the packets of /work/capture.pcap to nfcapd with flod, and prints what nfdump counts.
set -euo pipefail

mkdir /tmp/flows
nfcapd -w /tmp/flows -p 2055 -b 127.0.0.1 -B 64000000 -t 3600 >/tmp/nfcapd.log 2>&1 &
collector=$!
for _ in $(seq 100); do
    grep -q ':0807 ' /proc/net/udp && break # 0807 is port 2055
    sleep 0.1
done
/work/flod read -to 127.0.0.1:2055 /work/capture.pcap
# nfcapd has read everything when nothing waits in its socket.
for _ in $(seq 100); do
    [ "$(awk '$2 ~ /:0807$/ { split($5, q, ":"); print q[2] }' /proc/net/udp)" = 00000000 ] && break
    sleep 0.1
done
kill "$collector"
wait "$collector" || true
grep -i 'sequence\|error\|drop' /tmp/nfcapd.log >&2 || true
nfdump -r /tmp/flows/nfcapd.2* -I
