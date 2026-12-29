package rebuild

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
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
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := madeup.New(rand.New(rand.NewPCG(seed, 68)))
			h := newHistory(t, w, w.Remeasure)
			now := &w.Settings
			site := now.Sites[len(now.Sites)-1].ID
			for _, x := range now.Sites {
				if x.Kind == model.FieldSite && x.Behind == 0 {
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
	for name, x := range map[string]struct {
		leaving, says bool // the records that the line has, and what the settings say now
		want          uint64
	}{
		"both ends of the LANs, said late":    {true, true, 0},
		"both ends of the LANs, never said":   {true, false, 60},
		"arrivals, and the settings are off":  {false, true, 60},
		"arrivals, as every router should do": {false, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
			mark := model.Counted
			if x.leaving {
				mark = model.Extra // as flod stored it before anybody said more
			}
			w, s := metered(t, at, 60, 1, func(int) []model.Mark { return []model.Mark{mark} })
			if x.says {
				s.Interfaces[0].Measured = model.MeasuredLeaving
			}
			w.rebuild(w.rebuilder(testdb.Postgres(t), s, &flod{world: w, version: 3}), settings.RoleRebuild{Interfaces: []int64{501}, Rebuild: apitypes.Rebuild{Kind: "role", From: at, To: at.Add(time.Hour)}})
			if n := w.count("SELECT count() AS n FROM router_1m FINAL WHERE unmetered"); n != x.want {
				t.Errorf("%d minutes are not metered, want %d", n, x.want)
			}
			if n, counts := w.count("SELECT count() AS n FROM flow WHERE mark != 4"), x.want == 0; (n > 0) != counts {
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
