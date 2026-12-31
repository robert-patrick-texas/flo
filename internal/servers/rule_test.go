package servers

import (
	"bytes"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

// This file has the rule a second time, on purpose, and word for word as the design says it. It uses nothing of the package but its types. A
// faster Find, and a question to the flow database made of Pieces, must both give what it gives.

type end struct {
	a        netip.Addr
	protocol uint8
	port     uint16
	at       int64
}

// inside is a condition as a question puts it to the flow database: on 16 bytes, where IPv4 stands as ::ffff:a.b.c.d.
func inside(p netip.Prefix, a netip.Addr) bool {
	low, x, bits := p.Addr().As16(), a.As16(), p.Bits()
	if p.Addr().Is4() {
		bits += 96
	} else if a.Unmap().Is4() {
		return false // a prefix of IPv6 never holds IPv4 traffic
	}
	high := low
	for i := bits; i < 128; i++ {
		high[i/8] |= 0x80 >> (i % 8)
	}
	return bytes.Compare(low[:], x[:]) <= 0 && bytes.Compare(x[:], high[:]) <= 0
}

func condition(e *Entry, x end) bool {
	port := len(e.Ports) == 0
	for _, p := range e.Ports {
		port = port || x.port >= p.From && x.port <= p.To
	}
	return inside(e.Range, x.a) && port && (e.Protocol == 0 || e.Protocol == x.protocol) && (e.From == 0 || x.at >= e.From) && (e.To == 0 || x.at < e.To)
}

// winner takes the smallest range first. In it an entry with ports wins, then one with a protocol, then one without. nil: none.
func winner(list []Entry, x end) *Entry {
	for bits := 128; bits >= 0; bits-- {
		for _, level := range []func(*Entry) bool{
			func(e *Entry) bool { return len(e.Ports) > 0 },
			func(e *Entry) bool { return len(e.Ports) == 0 && e.Protocol != 0 },
			func(e *Entry) bool { return e.Protocol == 0 },
		} {
			var best *Entry
			for i := range list {
				e := &list[i]
				if e.Range.Bits() != bits || !level(e) || !condition(e, x) {
					continue
				}
				switch { // only what an import publishes can be there twice: what a person made wins, then the older server, then the public one
				case best == nil, e.Own && !best.Own:
					best = e
				case e.Own != best.Own:
				case e.Server < best.Server, e.Server == best.Server && e.Public:
					best = e
				}
			}
			if best != nil {
				return best
			}
		}
	}
	return nil
}

// wide makes an entry of any size around one of a few addresses, so that ranges of all lengths lie in one another.
func wide(r *rand.Rand, around []netip.Addr) Entry {
	e := some(r)
	a := around[r.IntN(len(around))]
	e.Range = netip.PrefixFrom(a, []int{0, 8, a.BitLen() / 2, a.BitLen() - 8, a.BitLen() - 1, a.BitLen()}[r.IntN(6)]).Masked()
	return e
}

func TestFindAndPiecesAreTheRuleOfTheDesign(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 1))
	var around []netip.Addr
	for _, a := range []string{"192.0.2.20", "192.0.2.21", "198.51.100.7", "2001:db8:d001:1::20", "2001:db8:d001:1::21", "2001:db8:d002::7"} {
		around = append(around, netip.MustParseAddr(a))
	}
	hits, none := 0, 0
	for range 400 {
		var list []Entry
		for range 1 + r.IntN(25) {
			list = append(list, wide(r, around))
		}
		x := table(t, list...)
		pieces := map[uint32][]Piece{}
		for _, server := range x.Servers() {
			pieces[server] = x.Pieces(server)
		}
		for range 200 {
			f := end{around[r.IntN(len(around))], []uint8{1, tcp, udp}[r.IntN(3)], uint16(r.IntN(8)), noon - 1 + r.Int64N(9)}
			if r.IntN(3) == 0 {
				f.a = f.a.Next()
			}
			if r.IntN(3) == 0 {
				f.a = netip.AddrFrom16(f.a.As16()) // IPv4 in the form of IPv6, as the flow database gives it
			}
			var want Entry
			if w := winner(list, f); w != nil {
				want, hits = *w, hits+1
			} else {
				none++
			}
			if got := x.Find(f.a, f.protocol, f.port, f.at); got != want.Server {
				t.Fatalf("%+v: Find gives the server %d, want %d\n%+v", f, got, want.Server, list)
			}
			for server, all := range pieces {
				for _, public := range []bool{false, true} {
					in := slices.ContainsFunc(all, func(p Piece) bool {
						return p.Public == public && condition(&p.Entry, f) && !slices.ContainsFunc(p.Not, func(e Entry) bool { return condition(&e, f) })
					})
					if in != (server == want.Server && public == want.Public) {
						t.Fatalf("%+v: in the pieces of %d (public %v): %v, want the server %d (public %v)\n%+v", f, server, public, in, want.Server, want.Public, list)
					}
				}
			}
		}
	}
	if hits < 20_000 || none < 5000 {
		t.Errorf("%d ends have a server and %d have none: the test proves little", hits, none)
	}
}

// A firewall publishes a port that lies in the ports of an entry of the same server. The entry says No, and the port is public all the same: else each
// client from the Internet would be a finding.
func TestAPublishedPortInAnEntryOfItsServer(t *testing.T) {
	in := netip.MustParsePrefix("192.0.2.20/32")
	x := table(t,
		Entry{Server: payroll, Range: in, Protocol: tcp, Ports: []PortRange{{8000, 9000}}, Own: true},
		Entry{Server: payroll, Range: in, Protocol: tcp, Ports: ports(8443), Public: true, Own: true})
	for port, want := range map[uint16]bool{8443: true, 8000: false} {
		if e := x.Entry(in.Addr(), tcp, port, noon); e == nil || e.Server != payroll || e.Public != want {
			t.Errorf("port %d: %+v, want public %v", port, e, want)
		}
	}
}
