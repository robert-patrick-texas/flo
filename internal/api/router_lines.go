package api

import (
	"slices"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// typed are the lines to type on a router, by what is wrong. docs/operations/routers.md has each block under a mark with the same name, and a test holds
// the two together.
var typed = map[string]apitypes.RouterLines{
	"look": {
		IosXe: "show flow interface GigabitEthernet0/0/0\nshow flow exporter FLO statistics\nshow flow monitor FLO-V4 cache\nshow flow monitor FLO-V4 statistics\nshow flow monitor FLO-V6 statistics",
		Junos: "show configuration interfaces ge-0/0/0 | display set | match sampling\nshow services accounting flow inline-jflow fpc-slot 0\nshow services accounting errors inline-jflow fpc-slot 0",
	},
	"timeouts": {
		IosXe: "flow monitor FLO-V4\n cache timeout active 60\n cache timeout inactive 15\nflow monitor FLO-V6\n cache timeout active 60\n cache timeout inactive 15",
		Junos: "set services flow-monitoring version-ipfix template FLO-V4 flow-active-timeout 60\nset services flow-monitoring version-ipfix template FLO-V4 flow-inactive-timeout 15\n" +
			"set services flow-monitoring version-ipfix template FLO-V6 flow-active-timeout 60\nset services flow-monitoring version-ipfix template FLO-V6 flow-inactive-timeout 15",
	},
	"clock": {IosXe: "ntp server 192.0.2.53", Junos: "set system ntp server 192.0.2.53"},
	"sampling": {
		IosXe: "interface GigabitEthernet0/0/0\n no ip flow monitor FLO-V4 sampler SAMPLER input\n no ipv6 flow monitor FLO-V6 sampler SAMPLER input\n ip flow monitor FLO-V4 input\n ipv6 flow monitor FLO-V6 input",
		Junos: "set forwarding-options sampling instance FLO input rate 1",
	},
	"input": {
		IosXe: "interface GigabitEthernet0/0/0\n ip flow monitor FLO-V4 input\n ipv6 flow monitor FLO-V6 input",
		Junos: "set interfaces ge-0/0/0 unit 0 family inet sampling input\nset interfaces ge-0/0/0 unit 0 family inet6 sampling input",
	},
	"output": {
		IosXe: "interface GigabitEthernet0/0/1\n ip flow monitor FLO-V4 output\n ipv6 flow monitor FLO-V6 output",
		Junos: "set interfaces ge-0/0/1 unit 0 family inet sampling output\nset interfaces ge-0/0/1 unit 0 family inet6 sampling output",
	},
	"no-output": {
		IosXe: "interface GigabitEthernet0/0/0\n no ip flow monitor FLO-V4 output\n no ipv6 flow monitor FLO-V6 output",
		Junos: "delete interfaces ge-0/0/0 unit 0 family inet sampling output\ndelete interfaces ge-0/0/0 unit 0 family inet6 sampling output",
	},
	"no-input": {
		IosXe: "interface GigabitEthernet0/0/0\n no ip flow monitor FLO-V4 input\n no ipv6 flow monitor FLO-V6 input",
		Junos: "delete interfaces ge-0/0/0 unit 0 family inet sampling input\ndelete interfaces ge-0/0/0 unit 0 family inet6 sampling input",
	},
	"fields": { // flo shows only the lines of the fields that are missing: see fieldLines
		IosXe: `flow record FLO-V4
 match ipv4 dscp
 match ipv4 protocol
 match ipv4 source address
 match ipv4 destination address
 match transport source-port
 match transport destination-port
 match interface input
 match flow direction
 match routing vrf input
 collect interface output
 collect routing next-hop address ipv4
 collect transport tcp flags
 collect counter bytes long
 collect counter packets long
 collect timestamp absolute first
 collect timestamp absolute last
!
flow record FLO-V6
 match ipv6 dscp
 match ipv6 protocol
 match ipv6 source address
 match ipv6 destination address
 match transport source-port
 match transport destination-port
 match interface input
 match flow direction
 match routing vrf input
 collect interface output
 collect routing next-hop address ipv6
 collect transport tcp flags
 collect counter bytes long
 collect counter packets long
 collect timestamp absolute first
 collect timestamp absolute last`,
		Junos: "set services flow-monitoring version-ipfix template FLO-V4 ipv4-template\nset services flow-monitoring version-ipfix template FLO-V6 ipv6-template",
	},
}

// wantedFields are the fields that flo asks for, by the name that internal/decode gives a missing one: the plain word for it, and what its line in the flow
// record says.
var wantedFields = map[string]struct{ word, line string }{
	"IPV4_SRC_ADDR": {"source address", "source address"}, "IPV4_DST_ADDR": {"destination address", "destination address"},
	"L4_SRC_PORT": {"source port", "source-port"}, "L4_DST_PORT": {"destination port", "destination-port"}, "PROTOCOL": {"protocol", "protocol"},
	"INPUT_SNMP": {"input interface", "interface input"}, "OUTPUT_SNMP": {"output interface", "interface output"},
	"FIRST_SWITCHED": {"start time", "absolute first"}, "LAST_SWITCHED": {"end time", "absolute last"},
	"IN_BYTES": {"bytes", "counter bytes"}, "IN_PKTS": {"packets", "counter packets"}, "TCP_FLAGS": {"TCP flags", "tcp flags"},
	"TOS": {"DSCP", "dscp"}, "IPV4_NEXT_HOP": {"next hop", "next-hop"}, "DIRECTION": {"direction", "flow direction"},
}

// fieldLines picks the lines of the missing fields out of the flow records, under the name of each record.
func fieldLines(missing []string) apitypes.RouterLines {
	var out []string
	for line := range strings.Lines(typed["fields"].IosXe) {
		line = strings.TrimRight(line, "\n")
		if strings.HasPrefix(line, "flow record") || slices.ContainsFunc(missing, func(field string) bool {
			return wantedFields[field].line != "" && strings.Contains(line, wantedFields[field].line)
		}) {
			out = append(out, line)
		}
	}
	return apitypes.RouterLines{IosXe: strings.Join(out, "\n"), Junos: typed["fields"].Junos}
}
