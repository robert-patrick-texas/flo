package tunnels

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Wrap says how the traffic of a tunnel is wrapped. The number stands in tunnel_5m and tunnel_1h, so it never changes.
type Wrap uint8

const (
	ESP      Wrap = 1 // protocol 50: IPsec without NAT
	ESPInUDP Wrap = 2 // UDP 4500 and 4501: IPsec behind NAT
	UDP      Wrap = 3 // any other UDP, such as DTLS, WireGuard and MASQUE
	TLS      Wrap = 4 // TCP
	Control  Wrap = 5 // UDP 500: IKE. It carries no traffic of people
)

// Wraps are all of them, in the order of their numbers.
var Wraps = []Wrap{ESP, ESPInUDP, UDP, TLS, Control}

var wrapWords = []string{"", "esp", "esp-udp", "udp", "tls", "control"}

// String gives the word of the API.
func (w Wrap) String() string {
	if int(w) < len(wrapWords) {
		return wrapWords[w]
	}
	return ""
}

const (
	portIKE           = 500
	portNAT           = 4500 // IPsec behind NAT (RFC 3948)
	portGlobalProtect = 4501
)

// wrapOf goes by the port of the gateway here, and then by that of the other end: a connector dials out from any port.
func wrapOf(protocol uint8, own, other uint16) Wrap {
	switch protocol {
	case esp:
		return ESP
	case tcp:
		return TLS
	}
	for _, port := range []uint16{own, other} {
		switch port {
		case portIKE:
			return Control
		case portNAT, portGlobalProtect:
			return ESPInUDP
		case 443:
			return UDP
		}
	}
	return UDP
}

// Port is a port of a gateway with its protocol. Its text is that of the search box: udp/10000.
type Port struct {
	Protocol uint8 // 6 or 17
	Port     uint16
}

var portWords = map[uint8]string{tcp: "tcp", udp: "udp"}

func (p Port) String() string { return portWords[p.Protocol] + "/" + strconv.Itoa(int(p.Port)) }

func (p Port) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

func (p *Port) UnmarshalText(text []byte) error {
	word, number, _ := strings.Cut(strings.ToLower(string(text)), "/")
	port, err := strconv.ParseUint(number, 10, 16)
	i := slices.IndexFunc([]uint8{tcp, udp}, func(n uint8) bool { return portWords[n] == word })
	if err != nil || port == 0 || i < 0 {
		return fmt.Errorf("%q is not a port: write it as udp/10000 or tcp/8443", text)
	}
	*p = Port{[]uint8{tcp, udp}[i], uint16(port)}
	return nil
}
