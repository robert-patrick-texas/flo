#!/usr/bin/env bash
# The update, back by hand, and forward again, while flows arrive. run.sh starts it.
# shellcheck source=packaging/tests/published/common.sh
source /test/published/common.sh
refused "it does not take a package that is signed by a key that it does not know" from new "$NEW"
trust
section "to $NEW, while flows arrive"
flows_files 2 2000
check "a network goes in from its files" import_network
busy=$(busiest)
before=$(things)
flows_send
sleep 15
check "flo self-update installs it" from new "$NEW"
check "flod runs it" is "$(running)" "$NEW"
check "every flow is stored once: $(flows_truth)" flows_end 200
check "nothing of the settings is gone" is "$(things)" "$before"
check "flo doctor has no fault" healthy
check "each counted byte is in one pair of hosts, and the busiest host has all of its own" await 300 paired
check "flo pairs lists them" flo pairs "$busy" --last 24h
check "flo path answers" flo path S01 outside --last 24h
section "back to $OLD by hand"
check "flo self-update --rollback" flo self-update --rollback --yes
check "flod runs $OLD" is "$(running)" "$OLD"
check "every flow is still there" flows_all
check "nothing of the settings is gone" is "$(things)" "$before"
check "no pair of hosts is gone, and none counts twice" await 300 paired
check "flo doctor has no fault" healthy
section "to $NEW again"
trust
check "flo self-update installs it a second time" from new "$NEW"
check "flod runs it" is "$(running)" "$NEW"
check "every flow is still there, once" flows_all
check "nothing of the first time counts twice" await 300 paired
finish
