package query

import (
	"strconv"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/category"
)

// The numbers of a packet that have a name everywhere: protocols, services and markings.

// A service is one number: the protocol and the port. Protocols without ports have port 0.
func parseService(w string) (uint32, bool) {
	name, port, both := strings.Cut(strings.ToLower(w), "/")
	p, ok := protocolNumber(name)
	if !ok || both != category.HasPorts(p) {
		return 0, false
	}
	if !both {
		return uint32(p) << 16, true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return uint32(p)<<16 | uint32(n), err == nil
}

func serviceName(n uint32) string {
	p := uint8(n >> 16)
	if !category.HasPorts(p) {
		return strings.ToLower(protocolName(p))
	}
	return strings.ToLower(protocolName(p)) + "/" + strconv.Itoa(int(n&0xffff))
}

// markings are the names of DSCP: RFC 2474, 2597, 3246, 5865 and 8622.
var markings = func() map[string]uint32 {
	m := map[string]uint32{"BE": 0, "DF": 0, "CS0": 0, "LE": 1, "VA": 44, "EF": 46}
	for c := range uint32(7) {
		m["CS"+itoa(c+1)] = 8 * (c + 1)
	}
	for c := range uint32(12) {
		m["AF"+itoa(c/3+1)+itoa(c%3+1)] = 8*(c/3+1) + 2*(c%3+1)
	}
	return m
}()

// dscpName gives "46, EF". A value without a name is its number.
func dscpName(n uint32) string {
	if n == 0 {
		return "0, best effort" // it has three names
	}
	for name, v := range markings {
		if v == n {
			return itoa(n) + ", " + name
		}
	}
	return itoa(n)
}

var protocols = map[uint8]string{1: "ICMP", 2: "IGMP", 4: "IPIP", 6: "TCP", 17: "UDP", 33: "DCCP", 41: "IPv6", 46: "RSVP", 47: "GRE", 50: "ESP", 51: "AH", 58: "ICMPv6", 88: "EIGRP", 89: "OSPF", 103: "PIM", 112: "VRRP", 115: "L2TP", 132: "SCTP", 136: "UDP-Lite"}

func protocolName(p uint8) string {
	if n, ok := protocols[p]; ok {
		return n
	}
	return "protocol-" + strconv.Itoa(int(p))
}

func protocolNumber(name string) (uint8, bool) {
	for p, n := range protocols {
		if strings.EqualFold(n, name) {
			return p, true
		}
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(name, "protocol-"), 10, 8)
	return uint8(n), err == nil
}

// portProtocols are those whose packets have ports.
func portProtocols() (out []uint32) {
	for p := range uint32(256) {
		if category.HasPorts(uint8(p)) {
			out = append(out, p)
		}
	}
	return out
}
