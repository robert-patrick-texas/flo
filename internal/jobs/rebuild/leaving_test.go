package rebuild

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/chdb"
	"github.com/robert-patrick-texas/flo/internal/counting/madeup"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
	"github.com/robert-patrick-texas/flo/internal/spool"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// TestAnyRebuildSettlesTheMeasuring: while the records came, people changed what the routers of field sites measure, and what the settings say of
// it. After one rebuild of any kind, also of one range that only one of the two records of a packet has, every record has the mark that a new one
// would get. So each packet counts once where the router made the record that the settings of now ask for, and else not at all.
func TestAnyRebuildSettlesTheMeasuring(t *testing.T) {
	t.Parallel()
	for seed := range seeds(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := madeup.New(rand.New(rand.NewPCG(seed, 68)))
			change, round := w.Remeasure, 0
			if seed%2 == 1 { // the routers give their indexes to others in the middle or after it all, and people change one thing at the end
				w.Renumber(time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC).Add(time.Duration(seed%4/2) * 30 * time.Minute))
				change = func() {
					if round++; round == 6 {
						w.Say()
					}
				}
			}
			h := newHistory(t, w, change)
			now := &w.Settings
			site := now.Sites[len(now.Sites)-1].ID
			for _, x := range now.Sites {
				if x.Kind == model.FieldSite && !x.Walled() {
					site = x.ID // of the people that the lines lead to
				}
			}
			kind := []apitypes.RebuildKind{"range", "site", "role"}[seed%3]
			id := map[apitypes.RebuildKind]int64{"range": int64(1000 + site), "site": int64(site), "role": int64(now.Interfaces[0].ID)}[kind]
			before := h.rows()
			h.rebuilt(now, kind, id)
			h.follows(now, "only "+string(kind), before, func(row) bool { return true })
			h.countsAsMeasured(now)
			if out := h.rebuilt(now, kind, id); out.Changed != 0 {
				t.Errorf("a second time %d records changed", out.Changed)
			}
		})
	}
}

// countsAsMeasured holds how often each packet counts against what the routers made of it.
func (h *history) countsAsMeasured(now *model.Settings) {
	h.t.Helper()
	counts := map[uint64]int{}
	for _, r := range h.rows() {
		if r.Mark == uint8(model.Counted) {
			counts[r.Bytes]++
		}
	}
	for number := range h.packets {
		x, want := &h.packets[number], 0
		if x.Told {
			want, _ = x.Arrived(now, x.Src.Site)
		} else if x.Seen && x.Measured(now) {
			want = 1
		}
		if n := counts[uint64(1000+number)]; n != want {
			h.t.Errorf("a packet of %s counts %d times, want %d: %+v", x.About, n, want, x)
		}
	}
	h.agrees()
}

// What the routers of a site measured, and what the settings say of it, by the coverage: both ends of the LANs, and then the settings say so; or
// the other way round. A rebuild gives each minute what flod would have said with the settings of now.
func TestTheCoverageOfAMeasuringThatWasSaidLate(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		leaving, says bool // the records that the line has, and what the settings say now
		want          uint64
		ends          bool // the traffic ends at the router: it has no output interface
	}{
		"both ends of the LANs, said late":    {true, true, 0, false},
		"both ends of the LANs, never said":   {true, false, 60, false},
		"arrivals, and the settings are off":  {false, true, 60, false},
		"arrivals of a tunnel that ends here": {false, true, 0, true},
		"arrivals, as every router should do": {false, false, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
			mark := model.Counted
			if x.leaving {
				mark = model.Extra // as flod stored it before anybody said more
			}
			w, s := metered(t, at, 60, 1, func(int) []model.Mark { return []model.Mark{mark} })
			if x.ends {
				must(t, chdb.Exec(t.Context(), w.db, "ALTER TABLE flow UPDATE out_if = 0 WHERE true SETTINGS mutations_sync = 2"))
			}
			if x.says {
				s.Interfaces[0].Measured = model.MeasuredLeaving
			}
			w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role", From: at, To: at.Add(time.Hour)}})
			if n := w.count("SELECT count() AS n FROM router_1m FINAL WHERE unmetered"); n != x.want {
				t.Errorf("%d minutes are not metered, want %d", n, x.want)
			}
			if n, counts := w.count("SELECT count() AS n FROM flow WHERE mark != 4"), x.want == 0 && !x.ends; (n > 0) != counts {
				t.Errorf("%d records count or are kept", n)
			}
		})
	}
}

// The routers of a site hang together by the rule of the peer router. r1 got a packet by its line and passed it over the LAN to r2, which counted
// it. Then people said that the line of r1 is measured where its traffic leaves, and that r2 has no hosts there. A rebuild of a range that has
// nothing to do with it counts the packet once all the same.
func TestTheRoutersOfASiteAreCountedTogether(t *testing.T) {
	t.Parallel()
	b, w := newBench(), empty(t, model.SystemClock{})
	b.settings.Routers = []model.Router{{ID: 301, Name: "r1", Site: 103}, {ID: 302, Name: "r2", Site: 103}}
	b.settings.Interfaces[0].Measured, b.settings.Interfaces[1].Role = model.MeasuredLeaving, model.RoleRouter
	b.settings.Interfaces[1].Addresses = []netip.Addr{netip.MustParseAddr("198.18.9.2")}
	one, two := b.flow(301, model.RoleFirewall, model.Extra), b.flow(302, model.RoleHosts, model.Counted)
	one.Leaving, one.NextHop = true, b.settings.Interfaces[1].Addresses[0]
	for _, f := range []*model.Flow{&one, &two} {
		f.Src, f.SrcFacts = netip.MustParseAddr("203.0.113.9"), model.Facts{Range: model.RangeInternet, Site: model.SiteOutside, Scope: model.ScopeInternet, Class: model.ClassInternet}
	}
	w.waiting, w.number = []*spool.Batch{{Number: 1, Collector: 1, Flows: []model.Flow{one, two}}}, 1
	w.deliver(0)
	w.rebuild(w.rebuilder(testdb.Postgres(t), b.settings, &flod{world: w, version: 3}), settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: "range", Id: 1001, From: b.at.Add(-time.Hour), To: b.at.Add(time.Hour)}})
	if got := w.text("SELECT toString(groupArray((router, in_role, mark))) AS n FROM (SELECT * FROM flow ORDER BY router)"); got != "[(301,4,1),(302,6,2)]" {
		t.Error(got)
	}
	w.agrees()
}

// remeasured spoils the interfaces of a site in the wrong settings, and gives a rebuild of a kind that puts it right.
func remeasured(right, wrong *model.Settings, code string, kind apitypes.RebuildKind, spoil func(*model.Interface)) settings.RoleRebuild {
	site := numbered(right, code)
	router := right.Routers[slices.IndexFunc(right.Routers, func(r model.Router) bool { return r.Site == site })].ID
	in := settings.RoleRebuild{Rebuild: apitypes.Rebuild{Kind: kind}}
	for i := range wrong.Interfaces {
		if p := &wrong.Interfaces[i]; p.Router == router {
			spoil(p)
			in.Interfaces = []int64{int64(p.ID)}
		}
	}
	switch kind {
	case "site":
		in.Id = int64(site)
	case "range": // the address of the line, which only the record of the arrival has
		in.Id = int64(right.Ranges[slices.IndexFunc(right.Ranges, func(r model.Range) bool { return r.Site == site && r.Scope == model.ScopeRegisteredRaw })].Number)
	}
	return in
}

// A person says late, or wrongly, where an interface is measured. After a rebuild of the role of one interface of each site, or of a range that
// only one of the two records of a packet has, every table says what it would say if that had been right from the start.
func TestARebuildIsAsIfTheMeasuringHadBeenRight(t *testing.T) {
	t.Parallel()
	const line, lan = "To the Internet", "Users"
	for name, x := range map[string]struct {
		spoil func(*model.Interface)
		kind  apitypes.RebuildKind
	}{
		"nobody had said it": {func(x *model.Interface) { x.Measured = "" }, "role"},
		"nobody had said it, and only a range is counted again": {func(x *model.Interface) { x.Measured = "" }, "range"},
		"the LANs said it too": {func(x *model.Interface) { x.Measured = model.MeasuredLeaving }, "role"},
		"the wrong way round": {func(x *model.Interface) {
			if x.Description == line {
				x.Measured = ""
			} else if x.Description == lan {
				x.Measured = model.MeasuredLeaving
			}
		}, "site"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := scenario(t, "case-lans")
			right := run.Network.Settings
			wrong := clone(t, right)
			jobs := []settings.RoleRebuild{remeasured(right, wrong, "S06", x.kind, x.spoil), remeasured(right, wrong, "S16", x.kind, x.spoil)}
			for i := range jobs {
				jobs[i].From, jobs[i].To = run.Scenario.From.Add(-time.Hour), run.Scenario.From.Add(2*time.Hour)
			}
			a, b := collected(t, run, wrong), collected(t, scenario(t, "case-lans"), right)
			b.deliver(0)
			a.deliver(1)
			if !a.differs(b, "site_pair_1m") {
				t.Fatal("the mistake made no difference")
			}
			r := a.rebuilder(testdb.Postgres(t), right, &flod{world: a, version: right.Version})
			for _, in := range jobs {
				a.rebuild(r, in)
			}
			a.same(b)
			a.agrees()
			for _, in := range jobs {
				if out := a.rebuild(r, in); out.Changed != 0 {
					t.Errorf("a second time %d records changed", out.Changed)
				}
			}
		})
	}
}
