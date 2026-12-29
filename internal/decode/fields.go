package decode

import nf "github.com/netsampler/goflow2/v2/decoders/netflow"

// Numbers of the fields that flo uses in more than one place. The registry of IPFIX has the same ones as NetFlow v9.
const (
	inBytes   = 1
	srcV4     = 8
	ifIndex   = 10
	dstV4     = 12
	outIndex  = 14
	outBytes  = 23
	srcV6     = 27
	dstV6     = 28
	direction = 61
	appID     = 95
	bootTime  = 160

	endReason = 136
)

// ActiveTimeout is what a record says in field 136 when its flow goes on.
const ActiveTimeout = 2

// The fields that hold the start and the end of a flow, and its packets. Any number of a row will do.
var (
	starts  = []uint16{22, 150, 152, 154, 156, 158}
	ends    = []uint16{21, 151, 153, 155, 157, 159}
	packets = []uint16{2, 24}
)

// names are the fields that flo knows, used or not. A page shows any other one by its number.
var names = map[uint16]string{
	1: "IN_BYTES", 2: "IN_PKTS", 3: "FLOWS", 4: "PROTOCOL", 5: "TOS", 6: "TCP_FLAGS", 7: "L4_SRC_PORT", 8: "IPV4_SRC_ADDR",
	9: "SRC_MASK", 10: "INPUT_SNMP", 11: "L4_DST_PORT", 12: "IPV4_DST_ADDR", 13: "DST_MASK", 14: "OUTPUT_SNMP",
	15: "IPV4_NEXT_HOP", 16: "SRC_AS", 17: "DST_AS", 18: "BGP_IPV4_NEXT_HOP", 21: "LAST_SWITCHED", 22: "FIRST_SWITCHED",
	23: "OUT_BYTES", 24: "OUT_PKTS", 25: "MIN_PKT_LNGTH", 26: "MAX_PKT_LNGTH", 27: "IPV6_SRC_ADDR", 28: "IPV6_DST_ADDR",
	29: "IPV6_SRC_MASK", 30: "IPV6_DST_MASK", 31: "IPV6_FLOW_LABEL", 32: "ICMP_TYPE", 34: "SAMPLING_INTERVAL",
	35: "SAMPLING_ALGORITHM", 36: "FLOW_ACTIVE_TIMEOUT", 37: "FLOW_INACTIVE_TIMEOUT", 48: "FLOW_SAMPLER_ID",
	49: "FLOW_SAMPLER_MODE", 50: "FLOW_SAMPLER_RANDOM_INTERVAL", 52: "MIN_TTL", 53: "MAX_TTL", 54: "IPV4_IDENT",
	55: "DST_TOS", 56: "IN_SRC_MAC", 57: "OUT_DST_MAC", 58: "SRC_VLAN", 59: "DST_VLAN", 60: "IP_PROTOCOL_VERSION",
	61: "DIRECTION", 62: "IPV6_NEXT_HOP", 63: "BGP_IPV6_NEXT_HOP", 70: "MPLS_LABEL_1", 80: "IN_DST_MAC", 81: "OUT_SRC_MAC",
	82: "IF_NAME", 83: "IF_DESC", 84: "SAMPLER_NAME", 85: "IN_PERMANENT_BYTES", 86: "IN_PERMANENT_PKTS",
	88: "FRAGMENT_OFFSET", 89: "FORWARDING_STATUS", 94: "APPLICATION_DESCRIPTION", 95: "APPLICATION_TAG",
	96: "APPLICATION_NAME", 130: "EXPORTER_IPV4_ADDRESS", 131: "EXPORTER_IPV6_ADDRESS", 141: "LINE_CARD_ID", 143: "METERING_PROCESS_ID",
	144: "EXPORTING_PROCESS_ID", 145: "TEMPLATE_ID", 149: "OBSERVATION_DOMAIN_ID", 136: "FLOW_END_REASON", 139: "ICMP_IPV6_TYPE", 148: "FLOW_ID", 150: "FLOW_START_SEC",
	151: "FLOW_END_SEC", 152: "FLOW_START_MILLISECONDS", 153: "FLOW_END_MILLISECONDS", 154: "FLOW_START_MICROSECONDS",
	155: "FLOW_END_MICROSECONDS", 156: "FLOW_START_NANOSECONDS", 157: "FLOW_END_NANOSECONDS", 158: "FLOW_START_DELTA_MICROSECONDS",
	159: "FLOW_END_DELTA_MICROSECONDS", 160: "SYSTEM_INIT_TIME_MILLISECONDS", 161: "FLOW_DURATION_MILLISECONDS",
	176: "ICMP_IPV4_TYPE_ONLY", 177: "ICMP_IPV4_CODE", 178: "ICMP_IPV6_TYPE_ONLY", 179: "ICMP_IPV6_CODE",
	195: "IP_DSCP", 210: "PADDING", 225: "POST_NAT_SRC_IPV4_ADDR", 226: "POST_NAT_DST_IPV4_ADDR", 234: "INGRESS_VRFID",
	235: "EGRESS_VRFID", 236: "VRF_NAME", 239: "BIFLOW_DIRECTION", 243: "DOT1Q_VLAN_ID", 252: "INGRESS_PHYSICAL_INTERFACE",
	253: "EGRESS_PHYSICAL_INTERFACE", 302: "SELECTOR_ID", 304: "SELECTOR_ALGORITHM", 305: "SAMPLING_PACKET_INTERVAL",
	306: "SAMPLING_PACKET_SPACE", 307: "SAMPLING_TIME_INTERVAL", 308: "SAMPLING_TIME_SPACE", 309: "SAMPLING_SIZE", 310: "SAMPLING_POPULATION",
	311: "SAMPLING_PROBABILITY",
}

// scopes are what option data of NetFlow v9 is about. They have numbers of their own.
var scopes = map[uint16]string{1: "SCOPE_SYSTEM", 2: "SCOPE_INTERFACE", 3: "SCOPE_LINE_CARD", 4: "SCOPE_CACHE", 5: "SCOPE_TEMPLATE"}

// ScopeName is the name of a scope field in NetFlow v9, or "" when flo does not know it.
func ScopeName(number uint16) string { return scopes[number] }

// FieldName is the usual name of a field, or "" when flo does not know it. Vendor fields have none.
func FieldName(f nf.Field) string {
	if f.Pen != 0 {
		return ""
	}
	return names[f.Type]
}

// asked are the fields of the published router settings (docs/design/requirements.md). Any number of a row will do.
var asked = [][]uint16{
	{srcV4, srcV6}, {dstV4, dstV6}, {7}, {11}, {4}, {ifIndex}, {outIndex}, starts, ends,
	{inBytes}, {2}, {6}, {5, 195}, {15, 62}, {direction},
}

// MissingFields names the fields that flo asks for and that no flow template in the list has.
func MissingFields(list []*Template) []string {
	out := []string{}
next:
	for _, row := range asked {
		for _, t := range list {
			if t.Flow() && t.has(row...) {
				continue next
			}
		}
		out = append(out, names[row[0]])
	}
	return out
}
