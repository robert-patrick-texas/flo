package query

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func matrix(field string, limit int64, when model.TimeRange) model.Query {
	return model.Query{View: "counted", Kind: "cross", GroupBy: []string{"src." + field, "dst." + field}, Limit: limit, Time: when}
}

// cellsOf gives each cell of a matrix as "from>to".
func cellsOf(a *model.Answer) map[string]uint64 {
	out := map[string]uint64{}
	for _, r := range a.Rows {
		out[r.Key[0].Id+">"+r.Key[1].Id] = number(r.In) + number(r.Out)
	}
	return out
}

// TestWhoSendsToWhom: each cell of the page Relationships is what one end sent to the other, whichever of them is near. The answer
// names the site of a silent router, because the page may not show 0 in its row.
func TestWhoSendsToWhom(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 7*time.Hour, 14)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, func(site uint32, _ model.Direction, at time.Time) float64 {
		if site == s02 && at.Hour() == 12 {
			return 0
		}
		return 1
	})
	q, when := querier(p, s), stretches[0]
	for field, of := range map[string]func(host) string{"site": func(h host) string { return itoa(h.Site) }, "organization": organizationOf, "group": groupOf} {
		want, total := map[string]uint64{}, uint64(0)
		for _, x := range list {
			if n := x.within(when.from.UnixMilli(), when.to.UnixMilli()).Bytes; n > 0 {
				want[of(x.src)+">"+of(x.dst)] += n
				total += n
			}
		}
		a := ask(t, q, matrix(field, 100, model.TimeRange{From: when.from, To: when.to}))
		if got := cellsOf(a); !maps.Equal(got, want) || number(a.Total.In)+number(a.Total.Out) != total || total == 0 {
			t.Errorf("by %s: %v\nwant %v", field, got, want)
		}
		if c := a.Info.Coverage; c.Status != apitypes.CoverageStatusIncomplete || len(c.Silent) != 1 || c.Silent[0].Site.Id != itoa(s02) || a.Info.SecondsIn != 6*3600 || a.Info.SecondsOut != 6*3600 {
			t.Errorf("by %s: %+v", field, a.Info)
		}
	}
}

// TestAHundredSites is the size of the page: 110 sites that all talk to each other. 100 have a row, and the others are one.
func TestAHundredSites(t *testing.T) {
	p, s := database(t), settings()
	const sites, first = 110, 1000
	var flows []model.Flow
	want, total := map[string]uint64{}, uint64(0)
	for i := range uint32(sites) {
		s.Sites = append(s.Sites, model.Site{ID: first + i, Code: fmt.Sprintf("S%d", first+i), Region: west, Kind: model.FieldSite})
		for k := range uint32(sites) {
			bytes := uint64(1000 * (sites - i) * (sites - k))
			x := talk{src: host{addr: ip("198.18.1.10"), Facts: model.Facts{Range: rangeS01, Site: first + i, Scope: model.ScopePrivate, Class: model.ClassInternal}}, dst: host{addr: ip("198.18.2.10"), Facts: model.Facts{Range: rangeS02, Site: first + k, Scope: model.ScopePrivate, Class: model.ClassInternal}},
				sport: 40000, dport: 443, proto: 6, app: web, bytes: bytes, packets: 1, from: at(14, 10).UnixMilli(), to: at(14, 11).UnixMilli(), started: model.BySource}
			flows = append(flows, talkFlow(x))
			from, to := itoa(first+i), itoa(first+k)
			if i >= 100 {
				from = ""
			}
			if k >= 100 {
				to = ""
			}
			want[from+">"+to] += bytes
			total += bytes
		}
	}
	store(t, p, flows)
	healthy(t, p, at(13, 0), now, nil)
	q := querier(p, s)
	begin := time.Now()
	a := ask(t, q, matrix("site", 100, model.TimeRange{From: at(14, 0), To: at(15, 0)}))
	t.Logf("%d cells in %v", len(a.Rows), time.Since(begin))
	if got := cellsOf(a); len(got) != 101*101 || !maps.Equal(got, want) || number(a.Total.In)+number(a.Total.Out) != total {
		t.Errorf("%d cells of %d, and %d + %d of %d bytes", len(got), len(want), number(a.Total.In), number(a.Total.Out), total)
	}
}

// shared works out what a host has with each other one, from the transfers alone. shown says which of them the question is about.
func shared(list []talk, when model.TimeRange, a string, shown func(talk) bool) map[string]*Shared {
	out := map[string]*Shared{}
	for _, x := range list {
		n := float64(x.within(when.From.UnixMilli(), when.To.UnixMilli()).Bytes)
		src, dst := x.src.addr.String(), x.dst.addr.String()
		if n == 0 || src != a && dst != a || !shown(x) {
			continue
		}
		other, by := dst, map[model.Initiator]bool{model.BySource: true}
		if src != a {
			other, by = src, map[model.Initiator]bool{model.ByDestination: true}
		}
		s := cmp.Or(out[other], &Shared{Address: other})
		if out[other] = s; src == a {
			s.Sent += n
		} else {
			s.Received += n
		}
		switch {
		case by[x.started]:
			s.Started += n
		case x.started != 0:
			s.Answered += n
		}
	}
	return out
}

func holdNeighbors(t *testing.T, name string, n Neighbors, want map[string]*Shared) {
	t.Helper()
	if n.Count != int64(len(want)) || len(n.Largest) != min(len(want), 4) {
		t.Errorf("%s: %s has %d neighbors and shows %d, want %d", name, n.Address, n.Count, len(n.Largest), len(want))
	}
	var all Shared
	for _, w := range want {
		all.Sent, all.Received, all.Started, all.Answered = all.Sent+w.Sent, all.Received+w.Received, all.Started+w.Started, all.Answered+w.Answered
	}
	if n.Sent != all.Sent || n.Received != all.Received || n.Started != all.Started || n.Answered != all.Answered {
		t.Errorf("%s: %+v, want %+v", name, n.Shared, all)
	}
	last := math.Inf(1)
	for _, g := range n.Largest {
		w := want[g.Address]
		if w == nil || g.Sent != w.Sent || g.Received != w.Received || g.Started != w.Started || g.Answered != w.Answered || g.Sent+g.Received > last {
			t.Errorf("%s: %s with %+v, want %+v", name, n.Address, g, w)
			continue
		}
		last = g.Sent + g.Received
	}
	for id, w := range want {
		if w.Sent+w.Received > last && !slices.ContainsFunc(n.Largest, func(g Shared) bool { return g.Address == id }) {
			t.Errorf("%s: %s is not among the largest", name, id)
		}
	}
}

// TestNeighbors: what two hosts share does not depend on the end that the selection is about, and what a host sent is not what
// left by an interface.
func TestNeighbors(t *testing.T) {
	p, s := database(t), settings()
	list := talks(s, 900, 7*time.Hour, 14)
	store(t, p, counted(list))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q, when := querier(p, s), model.TimeRange{From: stretches[0].from, To: stretches[0].to}
	open := []netip.Addr{ip("198.18.200.5"), ip("198.18.1.10"), ip("203.0.113.5")}
	hold := func(name string, view apitypes.QueryView, terms []model.Term, shown func(talk) bool) {
		t.Run(name, func(t *testing.T) {
			got, info, err := q.Neighbors(t.Context(), operator, NeighborsQuery{View: view, Hosts: open, Limit: 4, Selection: terms, Time: when})
			if err != nil || info.Resolution != apitypes.InfoResolutionRecords || !info.From.Equal(when.From) || !info.To.Equal(when.To) {
				t.Fatalf("%+v %v", info, err)
			}
			for i, a := range open {
				holdNeighbors(t, name, got[i], shared(list, when, a.String(), shown))
			}
		})
	}
	more := []choice{
		{name: "the far site alone", terms: []model.Term{is("far.site", "201")}, far: atSite(dc1)},
		{name: "the near group", terms: []model.Term{is("near.group", "100")}, near: func(h host) bool { return !outsideEnd(h) }},
	}
	for _, c := range slices.Concat(choices, more) {
		hold(c.name, "counted", c.terms, func(x talk) bool { _, ok := c.direction(x); return ok })
	}
	by := func(routers ...uint32) func(talk) bool { // the interface with index 1 is the WAN
		return func(x talk) bool {
			return slices.ContainsFunc(x.flows(), func(f model.Flow) bool { return slices.Contains(routers, f.Router) && (f.InIf == 1 || f.OutIf == 1) })
		}
	}
	hold("a router of a site", "interface", []model.Term{is("router", itoa(r01))}, by(r01))
	hold("a hub, where traffic comes and goes by one line", "interface", []model.Term{is("router", itoa(hub))}, by(hub))
	hold("two routers in a row", "interface", []model.Term{is("router", itoa(r01), itoa(hub))}, by(r01, hub))
}

// TestWhatANeighborIs: the site, the application and the names, and the coverage of a host that no site has.
func TestWhatANeighborIs(t *testing.T) {
	p, s := database(t), settings()
	mail := between(s, "198.18.200.5", "198.18.1.10", at(13, 0), 700)
	mail.app = backup
	store(t, p, counted([]talk{between(s, "198.18.1.10", "198.18.200.5", at(13, 0), 1000), mail, between(s, "203.0.113.5", "198.18.1.10", at(13, 0), 5), between(s, "198.18.1.10", "198.18.1.10", at(13, 0), 3)}))
	healthy(t, p, at(8, 0), at(15, 0), func(site uint32, _ model.Direction, _ time.Time) float64 {
		return map[bool]float64{true: 0, false: 1}[site == s02]
	})
	q := querier(p, s)
	ask := func(limit int, hosts ...netip.Addr) ([]Neighbors, model.Info) {
		got, info, err := q.Neighbors(t.Context(), reader, NeighborsQuery{View: "counted", Hosts: hosts, Limit: limit, Time: lastHours(6)})
		if err != nil {
			t.Fatal(err)
		}
		return got, info
	}
	got, _ := ask(50, ip("198.18.1.10"), ip("192.0.2.9"))
	pc := got[0]
	if pc.Name != "s01-ws-010.example.com" || pc.Site.Name != "S01" || pc.Count != 3 || pc.Sent != 1003 || pc.Received != 705 {
		t.Errorf("%+v", pc.Shared)
	}
	if l := pc.Largest[0]; l.Site.Name != "DC1" || l.App.Name != "Web browsing" || l.App.Kind != "category" || l.Slot != 4 {
		t.Errorf("%+v", l)
	}
	if l := pc.Largest[1]; l.Site.Name != "Outside" || l.Name != "203.0.113.5" {
		t.Errorf("%+v", l)
	}
	if quiet := got[1]; quiet.Count != 0 || quiet.Name != "192.0.2.9" || quiet.Largest != nil {
		t.Errorf("%+v", quiet)
	}
	// S02 is silent. An address outside can have traffic with it, and a host of S01 alone gets a note.
	for _, hosts := range [][]netip.Addr{{ip("203.0.113.5")}, {ip("198.18.1.10"), ip("203.0.113.5")}} {
		if _, info := ask(1, hosts...); info.Coverage.Status != "incomplete" || len(info.Coverage.Silent) != 1 {
			t.Errorf("%v: %+v", hosts, info.Coverage)
		}
	}
	if got, info := ask(1, ip("198.18.1.10")); got[0].Site.Name != "S01" || info.Coverage.Status != "incomplete" || len(info.Coverage.Silent) != 0 || !strings.Contains(strings.Join(info.Coverage.Notes, " "), "What S02 sent") {
		t.Errorf("%+v, %+v", got[0].Shared, info.Coverage)
	}
	// The selection has the data center at the far end, and the host is there: any site can be at the other one.
	if _, info, err := q.Neighbors(t.Context(), reader, NeighborsQuery{View: "counted", Hosts: []netip.Addr{ip("198.18.200.5")}, Limit: 1, Selection: []model.Term{is("far.site", itoa(dc1))}, Time: lastHours(6)}); err != nil || info.Coverage.Status != "incomplete" {
		t.Errorf("%+v %v", info.Coverage, err)
	}
	if _, _, err := q.Neighbors(t.Context(), reader, NeighborsQuery{View: "counted", Hosts: []netip.Addr{ip("198.18.1.10")}, Limit: 1, Selection: []model.Term{{Field: "bytes", Op: "over", Values: []string{"5"}}}, Time: lastHours(6)}); err == nil {
		t.Error("a size belongs to one conversation")
	}
}

// TestThePanelsOfAPair: a click on a cell chooses one of the two at each end, and the charts below the matrix then have all that the
// two share. Which one is near can depend on the rest of the selection, and the amounts in and out of the cells say it
// (inOrder in web/src/routes/insight/relationships/matrix.ts).
func TestThePanelsOfAPair(t *testing.T) {
	p, s := database(t), settings()
	store(t, p, counted(talks(s, 900, 7*time.Hour, 14)))
	healthy(t, p, now.Add(-7*time.Hour).Truncate(time.Hour), now, nil)
	q, when := querier(p, s), model.TimeRange{From: stretches[0].from, To: stretches[0].to}
	one, turned := 0, 0
	for _, k := range [][3]string{{"site", "site", "far.site"}, {"region", "region", "far.region"}, {"group", "near.group", "group"}} {
		for _, rest := range [][]model.Term{nil, {is("site", "101")}, {is("region", "101")}, {is("host", "198.18.1.10")}, {is("label", "101")}, {is("organization", "102")}, {is("far.site", "201")}, {is("group", "101")}, {is("app", "101")}} {
			if slices.ContainsFunc(rest, func(x model.Term) bool { return x.Field == k[1] || x.Field == k[2] }) {
				continue // the page takes it out
			}
			in := matrix(k[0], 100, when)
			in.Selection = rest
			ends := map[[2]string][2]uint64{} // what a pair shares, by which of the two is near
			for _, r := range ask(t, q, in).Rows {
				a, b, first, second := r.Key[0].Id, r.Key[1].Id, number(r.Out), number(r.In)
				if a > b {
					a, b, first, second = b, a, second, first
				}
				sum := ends[[2]string{a, b}]
				ends[[2]string{a, b}] = [2]uint64{sum[0] + first, sum[1] + second}
			}
			for pair, n := range ends {
				near, far := pair[0], pair[1]
				if rest != nil && n[1] > n[0] {
					near, far = far, near
					turned++
				}
				if rest != nil && near != far && min(n[0], n[1]) > 0 {
					continue // each order has a part, and the page says so
				}
				one++
				nearField := k[1]
				if near == far {
					nearField = "near." + k[0] // without an end, the other sites of a chosen region could be the near one
				}
				got := both(ask(t, q, model.Query{View: "counted", Kind: "total", Time: when, Selection: append(slices.Clone(rest), is(nearField, near), is(k[2], far))}).Total)
				if got[0]+got[1] != n[0]+n[1] {
					t.Errorf("%s %s and %s with %v: the charts have %d, and the cells %d", k[0], near, far, rest, got[0]+got[1], n[0]+n[1])
				}
			}
		}
	}
	if one < 50 || turned < 5 {
		t.Errorf("only %d pairs, %d of them turned", one, turned)
	}
}
