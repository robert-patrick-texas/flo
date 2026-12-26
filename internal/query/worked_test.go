package query

import (
	"net"
	"net/netip"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/model"
)

// TestWorkedFlows has the flows of contract/flows.md, each as the one record that counts, and asks which end is near and
// which way it goes with nothing selected. The numbers are those of the page.
func TestWorkedFlows(t *testing.T) {
	const s10, cloud = 110, 202
	const sOutside, sUnknown, sNone = model.SiteOutside, model.SiteUnknown, model.SiteNone
	in, out := model.In, model.Out
	flows := []struct {
		n, src, dst, near uint32
		way               model.Direction
	}{{1, s01, dc1, s01, out}, {2, dc1, s01, s01, in}, {3, s01, sOutside, s01, out}, {4, sOutside, s01, s01, in}, {5, s01, s02, s01, out}, {6, s01, s01, s01, out}, {7, s01, dc1, s01, out}, {8, s10, dc1, s10, out},
		{9, cloud, s01, s01, in}, {10, sOutside, dc1, dc1, in}, {11, s01, dc1, s01, out}, {12, s02, dc1, s02, out}, {13, s01, sNone, s01, out}, {14, sOutside, dc1, dc1, in}, {15, sUnknown, dc1, dc1, in},
		{16, dc1, sOutside, dc1, out}, {17, sOutside, s05, s05, in}, {18, s02, dc1, s02, out}, {19, sOutside, dc1, dc1, in}}
	p, s := database(t), settings()
	s.Sites = append(s.Sites, model.Site{ID: s10, Code: "S10", Region: east, Kind: model.FieldSite}, model.Site{ID: cloud, Code: "CLOUD", Region: east, Kind: model.DataCenter})
	var list []model.Flow
	for _, f := range flows {
		side := func(site uint32, a string) host {
			h := host{ip(a), model.Facts{Range: model.RangeUnassigned, Site: site, Scope: model.ScopePrivate, Class: model.ClassInternal}}
			switch site {
			case sOutside:
				h.Scope, h.Range = model.ScopeInternet, model.RangeInternet
			case sNone:
				h.Scope, h.Range = model.ScopeNone, model.RangeNone
			}
			return h
		}
		x := talk{src: side(f.src, "198.18.10.1"), dst: side(f.dst, "198.18.10.2"), sport: uint16(f.n), dport: 443, proto: 6, app: uint16(1000 + f.n), bytes: 1000, packets: 1, from: at(13, 0).UnixMilli(), to: at(13, 1).UnixMilli(), started: model.BySource}
		list = append(list, model.Flow{Record: model.Record{Router: r01, Start: x.from, End: x.to, Exported: x.to, Received: x.to, Src: x.src.addr, Dst: x.dst.addr, SrcPort: x.sport, DstPort: x.dport, Protocol: 6, Bytes: 1000, Packets: 1, InIf: 2, OutIf: 1},
			SrcFacts: x.src.Facts, DstFacts: x.dst.Facts, InRole: model.RoleHosts, Mark: model.Counted, Category: x.app, Rule: 1, Initiator: x.started})
		s.Categories = append(s.Categories, model.Category{ID: x.app, Name: "Flow " + itoa(f.n)})
	}
	store(t, p, list)
	healthy(t, p, at(12, 0), at(15, 0), nil)
	q := querier(p, s)
	// By site from site_pair, by range from range_pair, and by port from the records: the same answer.
	for _, by := range [][]string{{"app", "near.site"}, {"app", "near.site", "near.scope"}, {"app", "near.site", "dst.port"}} {
		a := ask(t, q, model.Query{View: "counted", Kind: "ranking", GroupBy: by, Limit: 100, Time: lastHours(3)})
		if len(a.Rows) != len(flows) {
			t.Fatalf("%v: %d rows", by, len(a.Rows))
		}
		for _, r := range a.Rows {
			for _, f := range flows {
				if r.Key[0].Id != itoa(1000+f.n) {
					continue
				}
				want := [2]uint64{}
				want[f.way-1] = 1000
				if r.Key[1].Id != itoa(f.near) || both(r) != want {
					t.Errorf("number %d by %v: near %s, %v. Want near %d, %s", f.n, by, r.Key[1].Name, both(r), f.near, f.way)
				}
			}
		}
	}
}

// TestDatabaseAway: a question says so in words, and what needs no flows still answers.
func TestDatabaseAway(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	where := l.Addr().String()
	_ = l.Close() // nobody listens there now
	pool, err := chdb.Open(t.Context(), chdb.Options{Address: where, Database: "flo", User: "default", Read: true})
	if err != nil {
		t.Skip("the pool needs its database at the start: ", err)
	}
	defer pool.Close()
	q := querier(pool, settings())
	if _, err := q.Query(t.Context(), operator, model.Query{View: "counted", Kind: "total", Time: lastHours(1)}); problem(err).Code != "database_away" {
		t.Errorf("%v", err)
	}
	if a, err := q.ExplainAddress(t.Context(), operator, netip.MustParseAddr("198.18.1.10")); err != nil || a.Site.Name != "S01" || !a.LastSeen.IsZero() {
		t.Errorf("%+v %v", a, err)
	}
}
