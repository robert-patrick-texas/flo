#!/usr/bin/env bash
# An update whose flo-worker cannot start, while flows arrive: the published release must go back by itself, and then run on. The daily timer installs a
# release at night, when nobody is there, so this must hold. Then the fault goes, and the same update passes. run.sh starts it.
# shellcheck source=packaging/tests/published/common.sh
source /test/published/common.sh
trust
flows_files 4 2000
check "a network goes in from its files" import_network
pg "INSERT INTO host_name (address, name, looked_up_at) VALUES ('198.18.1.10', 'pc-10.example.com', now())" >/dev/null
before=$(things)
section "$NEW cannot start"
mkdir -p /etc/systemd/system/flo-worker.service.d
printf '[Service]\nExecStartPre=/bin/bash -c "! /opt/flo/bin/flo --version | grep -qF \\" %s \\""\n' "$NEW" >/etc/systemd/system/flo-worker.service.d/fails.conf
systemctl daemon-reload
flows_send
sleep 15
refused "the update to $NEW says that it failed" from new "$NEW"
back=$(date +%s)
check "$OLD is installed again" bash -c "/opt/flo/bin/flo --version | grep -qF ' $OLD '"
check "flod runs $OLD" is "$(running)" "$OLD"
for u in flod flo-api flo-worker; do check "$u runs" systemctl is-active -q "$u"; done
check "nothing of the settings is gone" is "$(things)" "$before"
check "every flow is stored once: $(flows_truth)" flows_end 300
check "$OLD writes its minutes again" await 150 wrote "$OLD" "$back"
check "flo doctor has no fault" healthy
check "a search answers" flo top hosts --last 1h
section "the fault goes, and the same update passes"
rm /etc/systemd/system/flo-worker.service.d/fails.conf
systemctl daemon-reload
trust
check "flo self-update installs it" from new "$NEW"
check "flod runs it" is "$(running)" "$NEW"
check "every flow is still there, once" flows_all
check "nothing of the settings is gone" is "$(things)" "$before"
check "flo doctor has no fault" healthy
finish
