package query

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/servers"
)

// visits makes flows between the Internet and a few addresses inside, seen outside and inside, with some that nobody knows who began.
func visits(s *model.Settings, r *rand.Rand, n int) (out []model.Flow) {
	for range n {
		y := between(s, fmt.Sprintf("203.0.113.%d", 1+r.IntN(20)), "198.18.200.5", at(14, 0).Add(-time.Duration(r.IntN(170))*time.Minute), 1+r.Uint64N(1<<30))
		y.from = y.to - r.Int64N(50*60_000)
		y.sport, y.dport, y.proto = 50000, uint16(440+r.IntN(8)), []uint8{6, 17}[r.IntN(2)]
		y.started = []model.Initiator{model.BySource, model.BySource, model.ByDestination, model.ByUnknown}[r.IntN(4)]
		f := y.flows()[0]
		f.Dst = netip.AddrFrom4([4]byte{198, 18, 200, byte(1 + r.IntN(6))})
		f.Mark = []model.Mark{model.Counted, model.Counted, model.Outside, model.Kept}[r.IntN(4)]
		if r.IntN(2) == 0 { // what the server answers
			f.Src, f.Dst, f.SrcPort, f.DstPort, f.SrcFacts, f.DstFacts = f.Dst, f.Src, f.DstPort, f.SrcPort, f.DstFacts, f.SrcFacts
			f.Initiator = map[model.Initiator]model.Initiator{model.BySource: model.ByDestination, model.ByDestination: model.BySource, model.ByUnknown: model.ByUnknown}[f.Initiator]
		}
		out = append(out, f)
	}
	return out
}

// someServers makes entries of each kind at these addresses: with and without ports, in ranges, for a time, and public or not.
func someServers(t *testing.T, r *rand.Rand) *servers.Table {
	t.Helper()
	var list []servers.Entry
	for range 14 {
		e := servers.Entry{Server: uint32(payroll + r.IntN(4)), Range: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, 200, byte(1 + r.IntN(6))}), []int{32, 32, 32, 31, 29}[r.IntN(5)]).Masked(), Public: r.IntN(2) == 0, Own: true}
		if r.IntN(3) > 0 {
			e.Protocol = []uint8{6, 17}[r.IntN(2)]
			for range r.IntN(3) { // two of them can overlap
				from := uint16(440 + r.IntN(8))
				e.Ports = append(e.Ports, servers.PortRange{From: from, To: from + uint16(r.IntN(3))})
			}
		}
		if r.IntN(4) == 0 {
			e.From = at(12, 0).UnixMilli()
		}
		if r.IntN(4) == 0 {
			e.To = at(13, 0).UnixMilli()
		}
		list = append(list, e)
	}
	x, err := servers.New(list)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// atServer gives the end of a flow that is no client: which entry it has, and who came.
func atServer(x *servers.Table, f *model.Flow) (e *servers.Entry, client netip.Addr, began bool) {
	from, _ := f.Span()
	if f.SrcFacts.Site == model.SiteOutside {
		return x.Entry(f.Dst, f.Protocol, f.DstPort, from), f.Src, f.Initiator == model.BySource
	}
	return x.Entry(f.Src, f.Protocol, f.SrcPort, from), f.Dst, f.Initiator == model.ByDestination
}

// whoCame goes through all flows by the rule: the traffic of what is public, and the clients that reached what is not.
func whoCame(x *servers.Table, flows []model.Flow, when model.TimeRange) (map[uint32]Reached, map[uint32]map[netip.Addr]bool) {
	public, closed := map[uint32]Reached{}, map[uint32]map[netip.Addr]bool{}
	for i := range flows {
		f := &flows[i]
		e, client, began := atServer(x, f)
		if e == nil {
			continue
		}
		from, to := f.Span()
		sum, part := public[e.Server], share(f.Bytes, from, to, when.From.UnixMilli(), when.To.UnixMilli())
		switch {
		case e.Public && f.Mark == model.Outside:
			sum.OutsideBytes += part
		case e.Public && f.Mark == model.Counted:
			sum.InsideBytes += part
		case !e.Public && f.Mark == model.Counted && began:
			if closed[e.Server] == nil {
				closed[e.Server] = map[netip.Addr]bool{}
			}
			closed[e.Server][client] = true
		}
		public[e.Server] = sum
	}
	return public, closed
}

// TestWhoCameByTheRule: what the database finds is what the rule of internal/servers says of each flow, for made-up servers.
func TestWhoCameByTheRule(t *testing.T) {
	p, s := database(t), settings()
	r := rand.New(rand.NewPCG(4, 1))
	flows := visits(s, r, 1500)
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	when := lastHours(3)
	for round := range 25 {
		x := someServers(t, r)
		var list []Published
		for _, id := range x.Servers() {
			for _, one := range x.Pieces(id) {
				if one.Public {
					list = append(list, Published{Same: &one})
				}
			}
		}
		public, closed := whoCame(x, flows, when)
		q := querier(p, s, withFarm(x, december(1, 0, 0)))
		all, _, err := q.Reached(t.Context(), reader, when, list)
		if err != nil {
			t.Fatal(err)
		}
		got := map[uint32]Reached{}
		for i, one := range all {
			sum := got[list[i].Same.Server]
			sum.OutsideBytes, sum.InsideBytes = sum.OutsideBytes+one.OutsideBytes, sum.InsideBytes+one.InsideBytes
			got[list[i].Same.Server] = sum
		}
		if err := chdb.Exec(t.Context(), p, "TRUNCATE TABLE server_5m"); err != nil {
			t.Fatal(err)
		}
		summarize(t, p, flows, byServers(x)[:1], 1, 1)
		markCounted(t, p, 1, 1, 1, now, now, x.Mark())
		reached, err := q.ServersReached(t.Context(), reader)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range x.Servers() {
			if got[id] != public[id] {
				t.Errorf("round %d, server %d: %+v, want %+v", round, id, got[id], public[id])
			}
			if n := int64(len(closed[id])); reached[id] != n {
				t.Errorf("round %d, server %d: %d clients reached what is not public, want %d", round, id, reached[id], n)
			}
		}
	}
}

// TestManyAtTheirOwnAddress: thousands of addresses without NAT are one question, beside one that has NAT. So are many ranges.
func TestManyAtTheirOwnAddress(t *testing.T) {
	p, s := database(t), settings()
	var flows []model.Flow
	for i, a := range []string{"198.18.200.5", "198.18.200.6"} {
		y := between(s, "203.0.113.5", a, at(13, 0), uint64(1000*(i+1)))
		y.sport, y.dport = 50000, uint16(8443+i)
		f := y.flows()[0]
		f.Mark = model.Counted
		flows = append(flows, f)
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	list := []Published{{Protocol: 6, Public: netip.MustParseAddrPort("198.51.100.8:443"), Server: netip.MustParseAddrPort("198.18.200.5:8443")}}
	for i := range maxPublished - 1 {
		a := netip.AddrFrom4([4]byte{198, 18, byte(200 - i/250), byte(6 + i%250)})
		list = append(list, Published{Same: &servers.Piece{Entry: servers.Entry{Server: uint32(500 + i), Range: netip.PrefixFrom(a, 32), Protocol: 6, Ports: []servers.PortRange{{From: 8444, To: 8444}}, Public: true}}})
	}
	got, _, err := querier(p, s).Reached(t.Context(), reader, lastHours(4), list)
	if err != nil || got[0].InsideBytes != 1000 || got[1].InsideBytes != 2000 || got[2] != (Reached{}) {
		t.Fatalf("%v", err)
	}
	for i := range list[1:] { // the first of them is 198.18.200.6/31
		list[i+1].Same.Range = netip.PrefixFrom(list[i+1].Same.Range.Addr(), 31).Masked()
	}
	if got, _, err = querier(p, s).Reached(t.Context(), reader, lastHours(4), list[:maxPieces+1]); err != nil || got[0].InsideBytes != 1000 || got[1].InsideBytes != 2000 {
		t.Errorf("as many ranges as flo allows: %v", err)
	}
	if _, _, err = querier(p, s).Reached(t.Context(), reader, lastHours(4), list[:maxPieces+2]); !strings.Contains(problem(err).Title, "too many ranges") {
		t.Errorf("one more: %v", err)
	}
}

// TestWhoReachedAServer: only who began a connection from outside, to an entry that is not public, and was seen inside.
func TestWhoReachedAServer(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1700, Prefix: prefix("2001:db8:d001::/48"), Since: begin.AddDate(-1, 0, 0), Site: dc1, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	x, err := servers.New([]servers.Entry{
		{Server: payroll, Range: prefix("2001:db8:d001::20/128"), Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}}, Public: true, Own: true},
		{Server: payroll, Range: prefix("2001:db8:d001::20/128"), Own: true},
		{Server: files, Range: prefix("198.18.200.5/32"), Own: true}, {Server: files, Range: prefix("198.18.200.6/32"), Own: true},
		{Server: archive, Range: prefix("198.18.200.7/32"), Own: true}, {Server: oldMail, Range: prefix("198.18.200.8/32"), Protocol: 6, Ports: []servers.PortRange{{From: 25, To: 25}}, Public: true, Own: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	came := func(src, dst string, port uint16, mark model.Mark, started model.Initiator, hours int) model.Flow {
		y := between(s, src, dst, at(14, 0).Add(-time.Duration(hours)*time.Hour), 1000)
		y.sport, y.dport, y.started = 50000, port, started
		f := y.flows()[0]
		f.Mark = mark
		return f
	}
	answer := func(f model.Flow) model.Flow {
		f.Src, f.Dst, f.SrcPort, f.DstPort, f.SrcFacts, f.DstFacts, f.Initiator = f.Dst, f.Src, f.DstPort, f.SrcPort, f.DstFacts, f.SrcFacts, model.ByDestination
		return f
	}
	flows := []model.Flow{
		came("203.0.113.5", "2001:db8:d001::20", 443, model.Counted, model.BySource, 1), came("203.0.113.6", "2001:db8:d001::20", 22, model.Counted, model.BySource, 2), came("203.0.113.6", "2001:db8:d001::20", 23, model.Counted, model.BySource, 2),
		came("203.0.113.7", "2001:db8:d001::20", 22, model.Outside, model.BySource, 1), came("203.0.113.8", "2001:db8:d001::20", 22, model.Counted, model.ByUnknown, 1),
		came("203.0.113.9", "198.18.200.5", 445, model.Counted, model.BySource, 1), came("203.0.113.9", "198.18.200.6", 445, model.Counted, model.BySource, 1), answer(came("203.0.113.10", "198.18.200.6", 445, model.Counted, model.BySource, 20)),
		came("203.0.113.11", "198.18.200.5", 445, model.Counted, model.BySource, 40), came("203.0.113.12", "198.18.200.7", 445, model.Counted, model.ByDestination, 3), came("198.18.1.10", "198.18.200.7", 445, model.Counted, model.BySource, 3),
		came("203.0.113.13", "198.18.200.8", 25, model.Counted, model.BySource, 3),
	}
	partner := came("203.0.113.14", "198.18.200.7", 445, model.Counted, model.BySource, 3) // behind a VPN to the firewall: outside, but nobody of the Internet
	partner.SrcFacts.Class = model.ClassExtranet
	flows = append(flows, partner, answer(partner))
	store(t, p, flows)
	summarize(t, p, flows, byServers(x), 1, 1)
	q := querier(p, s, withFarm(x, december(1, 0, 0)))
	if got, err := q.ServersReached(t.Context(), reader); err != nil || got != nil {
		t.Errorf("nothing is counted, and it says %v (%v)", got, err)
	}
	markCounted(t, p, 1, 1, 1, now, now, x.Mark())
	got, err := q.ServersReached(t.Context(), reader)
	if want := map[uint32]int64{payroll: 1, files: 2, archive: 0, oldMail: 0}; err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("reached: %v, want %v (%v)", got, want, err)
	}
	asked := len(q.memory.kept)
	q.o.Clock.(*model.TestClock).Set(now.Add(2 * time.Minute))
	if again, err := q.ServersReached(t.Context(), reader); err != nil || fmt.Sprint(again) != fmt.Sprint(got) || len(q.memory.kept) != asked {
		t.Errorf("two minutes later: %v (%v), and %d answers of the database more", again, err, len(q.memory.kept)-asked)
	}
	q.o.Clock.(*model.TestClock).Set(now)
	for name, c := range map[string]struct {
		until time.Time
		mark  uint64
	}{"the count is behind": {now.Add(-LateAfter - time.Second), x.Mark()}, "the servers changed": {now, x.Mark() + 1}} {
		markCounted(t, p, 1, 1, 1, now, c.until, c.mark)
		if got, err := q.ServersReached(t.Context(), reader); err != nil || got != nil {
			t.Errorf("%s, and it says %v (%v)", name, got, err)
		}
	}
}

// TestReachedAtItsOwnAddress: without NAT the address is the same on both sides of the firewall. Beside it stands one with NAT.
func TestReachedAtItsOwnAddress(t *testing.T) {
	p, s := database(t), settings()
	s.Ranges = append(s.Ranges, model.Range{Number: 1700, Prefix: prefix("2001:db8:d001::/48"), Since: begin.AddDate(-1, 0, 0), Site: dc1, Scope: model.ScopeRegisteredRaw, Class: model.ClassInternal})
	x, err := servers.New([]servers.Entry{
		{Server: payroll, Range: prefix("2001:db8:d001::20/128"), Protocol: 6, Ports: []servers.PortRange{{From: 443, To: 443}, {From: 8000, To: 9000}}, Public: true, Own: true},
		{Server: files, Range: prefix("2001:db8:d001::/64"), Public: true, Own: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var flows []model.Flow
	for _, one := range []struct {
		src, dst string
		port     uint16
		mark     model.Mark
		bytes    uint64
	}{{"203.0.113.5", "2001:db8:d001::20", 443, model.Outside, 10}, {"203.0.113.5", "2001:db8:d001::20", 443, model.Counted, 20}, {"203.0.113.6", "2001:db8:d001::20", 8080, model.Outside, 40},
		{"203.0.113.7", "2001:db8:d001::20", 22, model.Counted, 80}, {"203.0.113.7", "2001:db8:d001::99", 22, model.Counted, 160}, {"198.18.1.10", "2001:db8:d001::20", 443, model.Counted, 320},
		{"203.0.113.8", "198.51.100.8", 443, model.Outside, 640}, {"203.0.113.8", "198.18.200.5", 8443, model.Counted, 1280}} {
		y := between(s, one.src, one.dst, at(13, 0), one.bytes)
		y.sport, y.dport = 50000, one.port
		f := talk{src: y.src, dst: hostOf(s, ip("198.18.200.5")), sport: y.sport, dport: y.dport, proto: 6, app: web, bytes: one.bytes, packets: 1, from: y.from, to: y.to, started: model.BySource}.flows()[0]
		f.Dst, f.DstFacts, f.Mark = y.dst.addr, y.dst.Facts, one.mark
		flows = append(flows, f)
	}
	store(t, p, flows)
	healthy(t, p, at(8, 0), at(15, 0), nil)
	q := querier(p, s)
	list := []Published{{Same: &x.Pieces(payroll)[0]}, {Protocol: 6, Public: netip.MustParseAddrPort("198.51.100.8:443"), Server: netip.MustParseAddrPort("198.18.200.5:8443")}, {Same: &x.Pieces(files)[0]}}
	got, _, err := q.Reached(t.Context(), reader, lastHours(4), list)
	want := []Reached{{OutsideBytes: 50, InsideBytes: 20, OutsideClients: 2, InsideClients: 1, BothClients: 1}, {OutsideBytes: 640, InsideBytes: 1280, OutsideClients: 1, InsideClients: 1, BothClients: 1}, {InsideBytes: 240, InsideClients: 1}}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%+v, want %+v (%v)", got, want, err)
	}
	if got, _, err := q.Reached(t.Context(), reader, lastHours(4), list[:1]); err != nil || got[0] != want[0] {
		t.Errorf("alone: %+v (%v)", got, err)
	}
}
