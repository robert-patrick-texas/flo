package enrich

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// large is the network of the plan's sizes: 500 routers with 8 interfaces, 100,000 ranges, a list of 5,000 prefixes
// and the categories that flo ships.
func large(t testing.TB) *model.Settings {
	s := network(t)
	for i := range uint32(500) {
		s.Routers = append(s.Routers, model.Router{ID: 1000 + i, Site: 1000 + i/2})
		for n := range uint32(8) {
			s.Interfaces = append(s.Interfaces, model.Interface{ID: 10_000 + i*8 + n, Router: 1000 + i, Role: []model.Role{fromHosts, wan}[n%2], Indexes: []model.IndexPeriod{{Index: n + 1}},
				Addresses: []netip.Addr{netip.AddrFrom4([4]byte{198, 19, byte(i), byte(n)})}})
		}
	}
	for i := range uint32(100_000) {
		s.Ranges = append(s.Ranges, model.Range{Number: 10_000 + i, Prefix: netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 1, 0x0d, 0xb8, byte(i >> 16), byte(i >> 8), byte(i)}), 56),
			Site: 1000 + i%250, Scope: model.ScopeRegistered, Class: model.ClassInternal})
	}
	list := model.Provider{Number: 1301}
	for i := range 5000 {
		list.Prefixes = append(list.Prefixes, netip.PrefixFrom(netip.AddrFrom4([4]byte{203, 0, byte(i >> 5), byte(i << 3)}), 29))
	}
	s.Providers = []model.Provider{list}
	s.Categories = nil
	for i, ports := range [][]uint16{nil, {1556, 9392, 13724}, {445, 139, 2049, 111}, {80, 443, 8080, 8443}, {1433, 1521, 3306}, {22, 23, 3389}, {53, 88, 123, 389}, {25, 110, 143}, {161, 514}} {
		x := model.Rule{Number: uint32(500 + i), Protocols: []uint8{6, 17}}
		if x.DSCP = []uint8{46, 34, 24}; ports != nil {
			x.DSCP = nil
		}
		for _, p := range ports {
			x.Ports = append(x.Ports, model.PortRange{From: p, To: p})
		}
		s.Categories = append(s.Categories, model.Category{ID: uint16(101 + i), Rules: []model.Rule{x}})
	}
	return s
}

func traffic(n int) []model.Record {
	rnd := rand.New(rand.NewPCG(1, 2))
	out := make([]model.Record, n)
	for i := range out {
		r := &out[i]
		*r = toInternet()
		r.Router, r.InIf = 1000+uint32(rnd.IntN(500)), 1+uint32(rnd.IntN(8))
		r.Src = netip.AddrFrom16([16]byte{0x20, 1, 0x0d, 0xb8, 0, byte(rnd.Uint32()), byte(rnd.Uint32()), 0, 15: 9})
		r.Dst = netip.AddrFrom4([4]byte{203, 0, byte(rnd.IntN(200)), byte(rnd.Uint32())})
		r.SrcPort, r.DstPort = uint16(32768+rnd.IntN(28000)), []uint16{443, 80, 53, 445, 9999}[rnd.IntN(5)]
		r.TCPFlags, r.NextHop = synAck, netip.AddrFrom4([4]byte{198, 19, byte(rnd.Uint32()), 1})
		r.Start += int64(i)
		r.Exported += int64(i)
	}
	return out
}

func TestEnrichAllocatesNothing(t *testing.T) {
	e := enricher(t, large(t))
	records, f, i := traffic(1000), model.Flow{}, 0
	if n := testing.AllocsPerRun(5000, func() {
		e.Enrich(&records[i%len(records)], &f)
		i++
	}); n != 0 {
		t.Errorf("%.1f allocations for a record", n)
	}
}

func BenchmarkEnrich(b *testing.B) {
	s := large(b)
	for _, tags := range []int{0, 20} {
		for i := range tags {
			s.Tags = append(s.Tags, model.Tag{ID: uint32(101 + i), Rules: []model.Rule{{Number: uint32(900 + i), Ports: []model.PortRange{{From: uint16(7000 + i), To: uint16(7000 + i)}}, Labels: []uint32{9}}}})
		}
		e, err := New(s, quiet)
		if err != nil {
			b.Fatal(err)
		}
		records := traffic(1 << 20)
		b.Run(fmt.Sprintf("tags=%d/one", tags), func(b *testing.B) {
			b.ReportAllocs()
			var f model.Flow
			for i := 0; b.Loop(); i++ {
				e.Enrich(&records[i&(1<<20-1)], &f)
			}
		})
		b.Run(fmt.Sprintf("tags=%d/all", tags), func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(p *testing.PB) {
				var f model.Flow
				for i := rand.IntN(1 << 20); p.Next(); i++ {
					e.Enrich(&records[i&(1<<20-1)], &f)
				}
			})
		})
	}
}

func BenchmarkUse(b *testing.B) {
	s := large(b)
	e := enricher(b, s)
	for b.Loop() {
		if err := e.Use(s); err != nil {
			b.Fatal(err)
		}
	}
}
