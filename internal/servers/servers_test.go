package servers

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

const (
	payroll, files, backup = 101, 102, 103

	tcp, udp = 6, 17
	noon     = 1_798_286_400_000 // 2026-12-26 12:00:00 UTC, in ms
)

func ports(list ...uint16) (out []PortRange) {
	for _, p := range list {
		out = append(out, PortRange{p, p})
	}
	return out
}

func table(t *testing.T, entries ...Entry) *Table {
	t.Helper()
	x, err := New(entries)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The rule of a routing table, step by step.
func TestWhichServerAnEndBelongsTo(t *testing.T) {
	in := netip.MustParsePrefix
	x := table(t,
		Entry{Server: files, Range: in("192.0.2.0/24"), Own: true},
		Entry{Server: backup, Range: in("192.0.2.0/24"), Protocol: tcp, Own: true},
		Entry{Server: payroll, Range: in("192.0.2.20/32"), Protocol: tcp, Ports: []PortRange{{443, 443}, {8000, 8100}}, Own: true},
		Entry{Server: payroll, Range: in("2001:db8:d001:1::20/128"), Public: true, Own: true},
		Entry{Server: payroll, Range: in("198.51.100.7/32"), Own: true, From: noon, To: noon + 1000},
		Entry{Server: 120, Range: in("203.0.113.5/32"), Protocol: tcp, Ports: ports(25), Public: true},
		Entry{Server: 110, Range: in("203.0.113.5/32"), Protocol: tcp, Ports: ports(25), Public: true},
		Entry{Server: 130, Range: in("203.0.113.5/32"), Protocol: tcp, Ports: ports(25), Own: true, To: noon})
	for _, c := range []struct {
		name     string
		address  string
		protocol uint8
		port     uint16
		at       int64
		want     uint32
	}{
		{"the port of the smallest range", "192.0.2.20", tcp, 443, noon, payroll},
		{"the last port of a range of ports", "192.0.2.20", tcp, 8100, noon, payroll},
		{"IPv4 in the form of IPv6", "::ffff:192.0.2.20", tcp, 443, noon, payroll},
		{"no port fits: the larger range, by its protocol", "192.0.2.20", tcp, 22, noon, backup},
		{"no protocol fits: the entry without one", "192.0.2.20", udp, 443, noon, files},
		{"IPv6", "2001:db8:d001:1::20", udp, 53, noon, payroll},
		{"in no entry", "2001:db8:d001:1::21", tcp, 443, noon, 0},
		{"before it begins", "198.51.100.7", tcp, 443, noon - 1, 0},
		{"its first moment", "198.51.100.7", tcp, 443, noon, payroll},
		{"its end is not in it", "198.51.100.7", tcp, 443, noon + 1000, 0},
		{"the checked entry wins over an import", "203.0.113.5", tcp, 25, noon - 1, 130},
		{"of two imports the older server wins", "203.0.113.5", tcp, 25, noon, 110},
	} {
		if got := x.Find(netip.MustParseAddr(c.address), c.protocol, c.port, c.at); got != c.want {
			t.Errorf("%s: the server %d, want %d", c.name, got, c.want)
		}
	}
	if got := x.Holding(netip.MustParseAddr("192.0.2.20"), noon); got != payroll {
		t.Errorf("192.0.2.20 is of the server %d, whatever the port, want %d", got, payroll)
	}
	if x := new(Table); x.Find(netip.MustParseAddr("192.0.2.20"), tcp, 443, noon) != 0 || x.Pieces(payroll) != nil {
		t.Error("a table without servers has one")
	}
}

func TestAnEntryThatIsNoConditionIsRefused(t *testing.T) {
	good := Entry{Server: payroll, Range: netip.MustParsePrefix("192.0.2.0/28"), Protocol: tcp, Ports: ports(443), From: 1, To: 2}
	table(t, good)
	for name, spoil := range map[string]func(*Entry){
		"no server":             func(e *Entry) { e.Server = 0 },
		"no range":              func(e *Entry) { e.Range = netip.Prefix{} },
		"an address in a range": func(e *Entry) { e.Range = netip.MustParsePrefix("192.0.2.5/28") },
		"IPv4 as IPv6":          func(e *Entry) { e.Range = netip.MustParsePrefix("::ffff:192.0.2.0/124") },
		"ports of any protocol": func(e *Entry) { e.Protocol = 0 },
		"ports backward":        func(e *Entry) { e.Ports = []PortRange{{443, 80}} },
		"an end before it":      func(e *Entry) { e.From = 2 },
	} {
		e := good
		spoil(&e)
		if _, err := New([]Entry{e}); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func some(r *rand.Rand) Entry {
	e := Entry{Server: 100 + r.Uint32N(6), Protocol: []uint8{0, tcp, udp}[r.IntN(3)], Public: r.IntN(2) == 0, Own: r.IntN(2) == 0}
	e.Range = netip.PrefixFrom(netip.AddrFrom4([4]byte{192, 0, 2, byte(r.IntN(16))}), 28+r.IntN(5)).Masked()
	if r.IntN(4) == 0 {
		e.Range = netip.PrefixFrom(netip.MustParseAddr("2001:db8::").Next(), 126+r.IntN(3)).Masked()
	}
	for range r.IntN(3) {
		if e.Protocol != 0 {
			from := uint16(1 + r.IntN(5))
			e.Ports = append(e.Ports, PortRange{from, from + uint16(r.IntN(2))})
		}
	}
	if r.IntN(3) == 0 {
		e.From = noon + r.Int64N(4)
	}
	if r.IntN(3) == 0 {
		e.To = max(e.From, noon) + 1 + r.Int64N(3)
	}
	return e
}

// The pieces of a server hold the flows that Find gives to it, and no other. Those that are not public hold the flows whose entry is not
// public.
func TestPiecesAreTheRule(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 0))
	fits := func(p Piece, a netip.Addr, protocol uint8, port uint16, at int64) bool {
		return p.Fits(a, protocol, port, at) && !slices.ContainsFunc(p.Not, func(e Entry) bool { return e.Fits(a, protocol, port, at) })
	}
	found := 0
	for range 300 {
		var list []Entry
		for range 1 + r.IntN(12) {
			list = append(list, some(r))
		}
		x := table(t, list...)
		for range 200 {
			a := netip.AddrFrom4([4]byte{192, 0, 2, byte(r.IntN(18))})
			if r.IntN(4) == 0 {
				a = netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 15: byte(r.IntN(5))})
			}
			protocol, port, at := []uint8{1, tcp, udp}[r.IntN(3)], uint16(r.IntN(8)), noon-1+r.Int64N(9)
			e := x.Entry(a, protocol, port, at)
			for server := uint32(100); server < 106; server++ {
				for _, public := range []bool{false, true} {
					in := slices.ContainsFunc(x.Pieces(server), func(p Piece) bool { return p.Public == public && fits(p, a, protocol, port, at) })
					if want := e != nil && e.Server == server && e.Public == public; in != want {
						t.Fatalf("%s protocol %d port %d at %d: in the pieces of %d (public %v): %v, want %v\n%+v", a, protocol, port, at-noon, server, public, in, want, list)
					}
				}
			}
			if e != nil {
				found++
			}
		}
	}
	if found < 10_000 {
		t.Errorf("only %d of the ends have a server: the test proves little", found)
	}
}

// The mark tells other rules from other words, and does not depend on the order in which the entries come.
func TestMark(t *testing.T) {
	a := Entry{Server: payroll, Range: netip.MustParsePrefix("192.0.2.20/32"), Protocol: tcp, Ports: ports(443), Own: true}
	b := Entry{Server: payroll, Range: netip.MustParsePrefix("192.0.2.21/32"), Protocol: tcp, Ports: ports(443), Own: true}
	public, other := a, a
	public.Public, other.Ports = true, ports(8443)
	mark := table(t, a, b).Mark()
	if table(t, b, a).Mark() != mark || table(t, public, b).Mark() != mark {
		t.Error("the same rule has another mark")
	}
	if table(t, other, b).Mark() == mark || table(t, b).Mark() == mark || new(Table).Mark() == mark {
		t.Error("another rule has the same mark")
	}
}

// Find is called for both ends of each flow: 5,000 servers must not cost more than a few.
func BenchmarkFind(b *testing.B) {
	r := rand.New(rand.NewPCG(4, 2))
	var list []Entry
	for i := range uint32(5000) {
		a := netip.AddrFrom4([4]byte{198, 18, byte(i >> 8), byte(i)})
		list = append(list, Entry{Server: 100 + i, Range: netip.PrefixFrom(a, 32), Protocol: tcp, Ports: ports(443), Own: true})
		if i%10 == 0 {
			list = append(list, Entry{Server: 100 + i, Range: netip.PrefixFrom(a, 28).Masked(), Own: true})
		}
	}
	x, err := New(list)
	if err != nil {
		b.Fatal(err)
	}
	ends := make([]netip.Addr, 1<<16)
	for i := range ends {
		ends[i] = netip.AddrFrom4([4]byte{198, 18, byte(r.IntN(64)), byte(r.IntN(256))})
	}
	for i := 0; b.Loop(); i++ {
		x.Find(ends[i%len(ends)], tcp, 443, noon)
	}
}
