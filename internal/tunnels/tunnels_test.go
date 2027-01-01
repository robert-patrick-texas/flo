package tunnels

import (
	"errors"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

func ip(text string) netip.Addr { return netip.MustParseAddr(text) }

func ranges(texts ...string) (out []netip.Prefix) {
	for _, x := range texts {
		out = append(out, netip.MustParsePrefix(x))
	}
	return out
}

func made(t *testing.T, list ...Tunnel) *Table {
	t.Helper()
	x, err := New(list)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestFind(t *testing.T) {
	east, west, partner := ip("203.0.113.90"), ip("203.0.113.106"), ip("198.51.100.44")
	person, website := ip("192.0.2.77"), ip("198.51.100.200")
	x := made(t,
		Tunnel{Number: 101, Outside: []netip.Addr{east, ip("2001:db8:90::1")}, Anybody: true, Ports: []Port{{udp, 10000}}},
		Tunnel{Number: 102, Outside: []netip.Addr{east}, Other: ranges("198.51.100.44/32")},
		Tunnel{Number: 103, Outside: []netip.Addr{west}, Other: ranges("198.51.100.0/25")})
	for _, c := range []struct {
		name             string
		src, dst         netip.Addr
		protocol         uint8
		srcPort, dstPort uint16
		tunnel           uint32
		in               bool
		wrap             Wrap
	}{
		{"a person sends ESP", person, east, esp, 0, 0, 101, true, ESP},
		{"and gets it", east, person, esp, 0, 0, 101, false, ESP},
		{"IPsec behind NAT", person, east, udp, 61022, 4500, 101, true, ESPInUDP},
		{"GlobalProtect", east, person, udp, 4501, 61022, 101, false, ESPInUDP},
		{"DTLS", person, east, udp, 61022, 443, 101, true, UDP},
		{"DTLS from a port that is 4500 by chance", person, east, udp, 4500, 443, 101, true, UDP},
		{"TLS", east, person, tcp, 443, 61022, 101, false, TLS},
		{"IKE", person, east, udp, 500, 500, 101, true, Control},
		{"a port that the admin added", person, east, udp, 61022, 10000, 101, true, UDP},
		{"over IPv6", ip("2001:db8:1::77"), ip("2001:db8:90::1"), esp, 0, 0, 101, true, ESP},
		{"in the form of the flow database", netip.AddrFrom16(person.As16()), netip.AddrFrom16(east.As16()), esp, 0, 0, 101, true, ESP},
		{"somebody inside uses the same address to a website", east, website, tcp, 51234, 443, 0, false, 0},
		{"and the answer", website, east, tcp, 443, 51234, 0, false, 0},
		{"a ping", person, east, 1, 0, 2048, 0, false, 0},
		{"the partner wins over anybody", partner, east, esp, 0, 0, 102, true, ESP},
		{"a connector dials out", west, ip("198.51.100.9"), udp, 51234, 4500, 103, false, ESPInUDP},
		{"and with any port", west, ip("198.51.100.9"), udp, 51234, 2408, 103, false, UDP},
		{"another end than that of the connector", west, website, udp, 51234, 4500, 0, false, 0},
		{"no gateway at all", person, website, esp, 0, 0, 0, false, 0},
	} {
		if tunnel, in, wrap := x.Find(c.src, c.dst, c.protocol, c.srcPort, c.dstPort); tunnel != c.tunnel || in != c.in || wrap != c.wrap {
			t.Errorf("%s: tunnel %d, in %v, %s. Want %d, %v, %s", c.name, tunnel, in, wrap, c.tunnel, c.in, c.wrap)
		}
	}
	if tunnel, _, _ := new(Table).Find(person, east, esp, 0, 0); tunnel != 0 {
		t.Errorf("without any tunnel it finds %d", tunnel)
	}
}

func TestTwoThatWouldTakeTheSame(t *testing.T) {
	a, b := ip("203.0.113.90"), ip("198.51.100.44")
	one := Tunnel{Number: 101, Outside: []netip.Addr{a}, Other: ranges("198.51.100.44/32")}
	for name, second := range map[string]Tunnel{
		"the same other end":                    {Number: 102, Outside: []netip.Addr{a}, Other: ranges("192.0.2.0/24", "198.51.100.44/32")},
		"the same line, typed from its far end": {Number: 102, Outside: []netip.Addr{b}, Other: ranges("203.0.113.90/32")},
	} {
		_, err := New([]Tunnel{second, one})
		if c, ok := errors.AsType[*Conflict](err); !ok || c.First != 101 || c.Second != 102 {
			t.Errorf("%s: %v", name, err)
		}
	}
	anybody := func(n uint32) Tunnel { return Tunnel{Number: n, Outside: []netip.Addr{a}, Anybody: true} }
	if _, err := New([]Tunnel{anybody(101), anybody(102)}); err == nil {
		t.Error("two tunnels take anybody at one address")
	}
	// A list changes by itself, so it never stops the others: what is typed wins, and then the lower number.
	listed := func(n uint32) Tunnel {
		return Tunnel{Number: n, Outside: []netip.Addr{a}, Listed: ranges("198.51.100.44/32", "192.0.2.0/24")}
	}
	x := made(t, listed(100), one, listed(102))
	for from, want := range map[netip.Addr]uint32{b: 101, ip("192.0.2.9"): 100} {
		if got, _, _ := x.Find(from, a, esp, 0, 0); got != want {
			t.Errorf("from %s: the tunnel %d, want %d", from, got, want)
		}
	}
}

func TestATunnelThatIsNone(t *testing.T) {
	a := []netip.Addr{ip("203.0.113.90")}
	for name, x := range map[string]Tunnel{
		"no number":             {Outside: a, Anybody: true},
		"no address":            {Number: 101, Anybody: true},
		"IPv4 in IPv6":          {Number: 101, Outside: []netip.Addr{ip("::ffff:203.0.113.90")}, Anybody: true},
		"a range with a rest":   {Number: 101, Outside: a, Other: []netip.Prefix{netip.MustParsePrefix("198.51.100.44/24")}},
		"anybody, and somebody": {Number: 101, Outside: a, Anybody: true, Other: ranges("198.51.100.0/24")},
	} {
		if _, err := New([]Tunnel{x}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A provider list that is empty now names nobody, and that is not anybody.
	if got, _, _ := made(t, Tunnel{Number: 101, Outside: a}).Find(ip("192.0.2.9"), a[0], esp, 0, 0); got != 0 {
		t.Errorf("an empty list takes %d", got)
	}
}

// plain is the rule a second time, on purpose, as the design says it: look at every tunnel, from both ends of the record.
func plain(list []Tunnel, src, dst netip.Addr, protocol uint8, srcPort, dstPort uint16) (tunnel uint32, in bool) {
	best := -2 // bits of the other end that the best one names. -1: anybody
	for _, x := range list {
		for _, inward := range []bool{true, false} {
			gateway, other, own := src, dst, srcPort
			if inward {
				gateway, other, own = dst, src, dstPort
			}
			if !slices.Contains(x.Outside, gateway) || protocol != esp && protocol != udp && protocol != tcp {
				continue
			}
			bits := -2
			for _, p := range x.Other {
				if p.Contains(other) {
					bits = max(bits, p.Bits())
				}
			}
			known := protocol == esp || own == 443 || protocol == udp && (own == 500 || own == 4500 || own == 4501) || slices.Contains(x.Ports, Port{protocol, own})
			if x.Anybody && known {
				bits = -1
			}
			lower := map[bool]netip.Addr{true: dst, false: src}[inward].Less(other) // of two addresses of one tunnel, the lower one is the gateway
			if bits > best || bits == best && bits > -2 && (x.Number < tunnel || x.Number == tunnel && lower) {
				best, tunnel, in = bits, x.Number, inward
			}
		}
	}
	return tunnel, in
}

// some makes a tunnel between a few addresses, so that the tunnels of a test meet often.
func some(r *rand.Rand, number uint32, pick func() netip.Addr) Tunnel {
	x := Tunnel{Number: number, Outside: []netip.Addr{pick()}, Anybody: r.IntN(3) == 0}
	if other := pick(); r.IntN(3) == 0 && other != x.Outside[0] {
		x.Outside = append(x.Outside, other)
	}
	for range 1 + r.IntN(3) {
		if a := pick(); !x.Anybody {
			x.Other = append(x.Other, netip.PrefixFrom(a, []int{0, a.BitLen() / 2, a.BitLen() - 7, a.BitLen()}[r.IntN(4)]).Masked())
		}
	}
	if r.IntN(2) == 0 {
		x.Ports = []Port{{udp, 10000}}
	}
	return x
}

func TestFindIsTheRuleOfTheDesign(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 0))
	var all []netip.Addr
	for _, net := range []string{"203.0.113.", "198.51.100."} {
		for _, host := range []string{"1", "2", "3", "129", "130"} {
			all = append(all, ip(net+host))
		}
	}
	all = append(all, ip("2001:db8::1"), ip("2001:db8::2"), ip("2001:db8:1::1"))
	pick := func() netip.Addr { return all[r.IntN(len(all))] }
	ports := []uint16{500, 4500, 4501, 443, 10000, 51234}
	found, tables := 0, 0
	for tables < 400 {
		var list []Tunnel
		for n := range 1 + r.IntN(8) {
			list = append(list, some(r, uint32(101+n), pick))
		}
		table, err := New(list)
		if err != nil {
			if _, ok := errors.AsType[*Conflict](err); !ok {
				t.Fatal(err)
			}
			continue
		}
		tables++
		for range 300 {
			src, dst, protocol, from, to := pick(), pick(), []uint8{1, tcp, udp, esp}[r.IntN(4)], ports[r.IntN(len(ports))], ports[r.IntN(len(ports))]
			if src == dst || src.Is4() != dst.Is4() {
				continue
			}
			tunnel, in, wrap := table.Find(src, dst, protocol, from, to)
			want, wantIn := plain(list, src, dst, protocol, from, to)
			if tunnel != want || in != wantIn || (wrap == 0) != (want == 0) {
				t.Fatalf("%s:%d > %s:%d, protocol %d: tunnel %d, in %v, %q. Want %d, %v\n%+v", src, from, dst, to, protocol, tunnel, in, wrap, want, wantIn, list)
			}
			// Both directions of a conversation are of one tunnel.
			if back, backIn, _ := table.Find(dst, src, protocol, to, from); back != tunnel || tunnel != 0 && backIn == in {
				t.Fatalf("%s > %s: the tunnel %d (in %v), and back %d (in %v)", src, dst, tunnel, in, back, backIn)
			}
			if tunnel != 0 {
				found++
			}
		}
	}
	if found < 10_000 {
		t.Errorf("only %d records have a tunnel: the test proves little", found)
	}
}

func TestTheMarkIsThatOfTheRule(t *testing.T) {
	a, b := Tunnel{Number: 101, Outside: []netip.Addr{ip("203.0.113.90")}, Anybody: true}, Tunnel{Number: 102, Outside: []netip.Addr{ip("203.0.113.91")}, Listed: ranges("192.0.2.0/24", "198.51.100.0/24")}
	turned := b
	turned.Listed = ranges("198.51.100.0/24", "192.0.2.0/24")
	mark := made(t, a, b).Mark()
	if mark == 0 || mark != made(t, turned, a).Mark() {
		t.Error("the order of the tunnels or of a list changes the mark")
	}
	if !slices.Equal(turned.Listed, ranges("198.51.100.0/24", "192.0.2.0/24")) {
		t.Error("the table changed a list that others read at the same time")
	}
	a.Ports = []Port{{udp, 10000}}
	if mark == made(t, a, b).Mark() || made(t).Mark() != 0 {
		t.Error("a new port does not change the mark, or no tunnel has one")
	}
}

func TestPorts(t *testing.T) {
	var p Port
	if err := p.UnmarshalText([]byte("UDP/10000")); err != nil || p != (Port{udp, 10000}) || p.String() != "udp/10000" {
		t.Errorf("%v, %v", p, err)
	}
	for _, text := range []string{"", "udp", "udp/0", "icmp/8", "udp/70000", "10000"} {
		if p.UnmarshalText([]byte(text)) == nil {
			t.Errorf("%q is a port", text)
		}
	}
	for _, w := range Wraps {
		if w.String() == "" {
			t.Errorf("the wrap %d has no word", w)
		}
	}
}
